package service

import (
	"context"
	"errors"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
	"github.com/7innng/mornstack/internal/store"
)

const maxPendingPlans = 32

func (s *Service) signalWork() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Routes and profiles wait in indexed SQLite states. Only one record is
// materialized, and queued plans hold metadata rather than captured payloads.
func (s *Service) work() {
	for {
		if s.withRuntime() {
			continue
		}
		due, found, err := s.store.NextTodayWake(s.ctx)
		var alarm <-chan time.Time
		var timer *time.Timer
		if err == nil && found {
			delay := time.Unix(0, due).Sub(s.now())
			timer = time.NewTimer(max(delay, time.Second))
			alarm = timer.C
		}
		select {
		case <-s.ctx.Done():
		case <-s.wake:
		case <-alarm:
		}
		if timer != nil {
			timer.Stop()
		}
		if s.ctx.Err() != nil {
			s.cancelPending()
			return
		}
	}
}

func (s *Service) withRuntime() bool {
	if s.ctx.Err() != nil {
		return false
	}
	select {
	case s.slot <- struct{}{}:
		defer func() { <-s.slot }()
		return s.nextWork()
	case <-s.ctx.Done():
		return false
	}
}

func (s *Service) nextWork() bool {
	s.mu.Lock()
	urgentPlan := s.urgentPlanID
	urgentProfile := s.urgentProfileID
	s.mu.Unlock()

	if urgentPlan != "" {
		if job := s.takePlanByID(urgentPlan); job != nil {
			s.execute(job)
			return true
		}
		s.mu.Lock()
		if s.urgentPlanID == urgentPlan {
			s.urgentPlanID = ""
		}
		s.mu.Unlock()
	}
	if urgentProfile != "" {
		if s.processProfileByID(urgentProfile) {
			return true
		}
		s.mu.Lock()
		if s.urgentProfileID == urgentProfile {
			s.urgentProfileID = ""
		}
		s.mu.Unlock()
	}

	if s.processRoute() {
		return true
	}
	s.dispatchToday()
	if job := s.takePlan(false); job != nil {
		s.execute(job)
		return true
	}
	if s.processProfileByID("") {
		return true
	}
	if job := s.takePlan(true); job != nil {
		s.execute(job)
		return true
	}
	return false
}

func (s *Service) takePlanByID(runID string) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, job := range s.pending {
		if job.run.ID == runID {
			copy(s.pending[i:], s.pending[i+1:])
			s.pending[len(s.pending)-1] = nil
			s.pending = s.pending[:len(s.pending)-1]
			if s.urgentPlanID == runID {
				s.urgentPlanID = ""
			}
			return job
		}
	}
	return nil
}

func (s *Service) takePlan(nightly bool) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, job := range s.pending {
		if (job.run.Trigger == model.Nightly) == nightly {
			copy(s.pending[i:], s.pending[i+1:])
			s.pending[len(s.pending)-1] = nil
			s.pending = s.pending[:len(s.pending)-1]
			return job
		}
	}
	return nil
}

func (s *Service) cancelPending() {
	for _, nightly := range []bool{false, true} {
		for {
			job := s.takePlan(nightly)
			if job == nil {
				break
			}
			s.finish(job.ctx, job.run, nil, nil, false, "", nil, context.Canceled)
		}
	}
}

func (s *Service) processRoute() bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	job, found, err := s.store.StartRoute(s.ctx)
	if err != nil || !found {
		s.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
	started := s.now()
	s.backgroundCancel, s.routingActive = cancel, true
	s.activeItem = &model.QueueItem{
		ID:         "route:" + job.Item.ID,
		Kind:       model.QueueRoute,
		State:      model.QueueRunning,
		Title:      todoQueueTitle(job.Item),
		TargetDate: job.Item.TargetDate,
		Stage:      "routing",
		StartedAt:  &started,
		CanCancel:  true,
	}
	record, settingsErr := s.store.GetSettings(s.ctx)
	s.mu.Unlock()

	s.send(TodoRouted, job.Item)
	s.emitQueue()
	result := manualChoice("Automatic routing is unavailable. Choose a project.")
	if settingsErr == nil {
		result = s.route(ctx, record.Settings, job)
	}
	// User edits or reassignment can supersede this decision while Codex runs.
	s.mu.Lock()
	if ctx.Err() != nil {
		result = manualChoice("Automatic routing did not finish. Choose a project or retry.")
	}
	cancel()
	s.backgroundCancel = nil
	s.activeItem = nil
	if s.closed {
		s.routingActive = false
		s.mu.Unlock()
		return true
	}
	item, applied, err := s.store.FinishRoute(context.Background(), job, result, s.now())
	s.routingActive = false
	if s.collectionPending {
		s.collect()
	}
	s.mu.Unlock()
	if err == nil && applied {
		s.send(TodoRouted, item)
	}
	s.emitQueue()
	return true
}

func manualChoice(reason string) model.RouteDecision {
	return model.RouteDecision{Decision: "needs_confirmation", Reason: reason, Candidates: []model.RouteCandidate{}}
}

func (s *Service) route(ctx context.Context, settings model.Settings, job store.RoutingJob) model.RouteDecision {
	decision, err := s.store.LocalRoute(ctx, job.Item.Text)
	if err != nil {
		return manualChoice("Could not read the project list. Choose a project.")
	}
	if decision.Decision != "" {
		return decision
	}
	if !settings.AutoRouteEnabled || !settings.ConsentGranted {
		return manualChoice("Automatic routing is off or not authorized. Choose a project.")
	}
	profiles, err := s.store.RoutingProfiles(ctx, planner.MaxRoutingProjects+1)
	if err != nil {
		return manualChoice("Could not read the project profiles. Choose a project.")
	}
	engine, ok := s.planner.(interface {
		RouteTodo(context.Context, model.Settings, planner.RoutingRequest) (model.RouteDecision, error)
	})
	if !ok || len(profiles) > planner.MaxRoutingProjects {
		return manualChoice("Automatic routing is unavailable for this project list. Choose a project.")
	}
	images := make(map[string]string, len(job.Item.Images))
	for _, image := range job.Item.Images {
		path, err := s.archive.Path(image)
		if err != nil {
			return manualChoice("A screenshot is unavailable. Choose a project.")
		}
		images[image.ID] = path
	}
	result, err := engine.RouteTodo(ctx, settings, planner.RoutingRequest{Todo: job.Item, Profiles: profiles, ImagePaths: images})
	if err != nil {
		return manualChoice("Could not evaluate the capture automatically. Choose a project or retry.")
	}
	result, err = planner.ValidateRoute(result, profiles)
	if err != nil {
		return manualChoice("Could not verify the routing result. Choose a project or retry.")
	}
	return result
}

func (s *Service) processProfileByID(onlyProjectID string) bool {
	engine, ok := s.planner.(interface {
		ProfileProject(context.Context, model.Settings, model.Project) (model.ProfileContent, error)
	})
	if !ok {
		return false
	}
	s.mu.Lock()
	record, err := s.store.GetSettings(s.ctx)
	if err != nil || s.closed || !record.Settings.ConsentGranted {
		s.mu.Unlock()
		return false
	}
	var (
		project model.Project
		profile model.ProjectProfile
		found   bool
	)
	if onlyProjectID != "" {
		project, profile, found, err = s.store.StartProfileByID(s.ctx, onlyProjectID)
	} else {
		project, profile, found, err = s.store.StartProfile(s.ctx)
	}
	if err != nil || !found {
		s.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, min(s.timeout, 8*time.Minute))
	started := s.now()
	s.backgroundCancel = cancel
	if s.urgentProfileID == project.ID {
		s.urgentProfileID = ""
	}
	s.activeItem = &model.QueueItem{
		ID:        "profile:" + project.ID,
		Kind:      model.QueueProfile,
		State:     model.QueueRunning,
		Title:     project.Name,
		ProjectID: project.ID,
		Stage:     "profiling",
		StartedAt: &started,
		CanCancel: true,
	}
	s.mu.Unlock()

	s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: project.ID, Profile: profile})
	s.emitQueue()
	var repoIdx repoIndex
	if record.Settings.ConnectionMode != model.API {
		repoIdx = scanProjectRepoIndex(project.Path)
	}
	var content model.ProfileContent
	var failure error
	if streamProf, ok := s.planner.(interface {
		ProfileProjectWithProgress(context.Context, model.Settings, model.Project, model.ProjectProfile, []string, []string, planner.StreamReport) (model.ProfileContent, error)
	}); ok {
		if record.Settings.ConnectionMode != model.API && s.updateActiveProgress("profile:"+project.ID, "profiling", "正在读取项目目录与关键页面…", 0, 0) {
			s.emitQueue()
		}
		content, failure = streamProf.ProfileProjectWithProgress(ctx, record.Settings, project, profile, repoIdx.PageFiles, repoIdx.BackendFiles, func(u planner.StreamUpdate) {
			stage := u.Stage
			if stage == "" {
				stage = "profiling"
			}
			if s.updateActiveProgress("profile:"+project.ID, stage, u.Detail, u.StepCount, u.FilesRead) {
				s.emitQueue()
			}
		})
	} else if rich, ok := s.planner.(interface {
		ProfileProjectWithContext(context.Context, model.Settings, model.Project, model.ProjectProfile, []string, []string) (model.ProfileContent, error)
	}); ok {
		content, failure = rich.ProfileProjectWithContext(ctx, record.Settings, project, profile, repoIdx.PageFiles, repoIdx.BackendFiles)
	} else {
		content, failure = engine.ProfileProject(ctx, record.Settings, project)
	}
	if failure == nil {
		failure = planner.ValidateProfile(content)
	}
	s.mu.Lock()
	if ctx.Err() != nil && failure == nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			failure = model.NewError(model.TimedOut, "Project profiling reached its time limit. Click retry to run again.")
		} else {
			failure = model.NewError(model.Canceled, "Project profiling stopped before completion.")
		}
	}
	cancel()
	s.backgroundCancel = nil
	s.activeItem = nil
	if s.closed {
		s.mu.Unlock()
		return true
	}
	var safe *model.Error
	commitHash := ""
	if failure != nil {
		safe = model.PublicError(failure)
	} else {
		commitHash = readGitHead(project.Path)
	}
	profile, applied, err := s.store.FinishProfile(context.Background(), project, content, commitHash, safe, s.now())
	s.mu.Unlock()
	if err == nil && applied {
		s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: project.ID, Profile: profile})
	}
	s.emitQueue()
	return true
}

func (s *Service) dispatchToday() {
	now := s.now()
	entry, found, err := s.store.NextTodayDispatch(s.ctx, now)
	if err != nil || !found {
		return
	}
	settings, err := s.GetSettings()
	if err != nil {
		return
	}
	if entry.Date == now.Format(model.DateLayout) && settings.ConsentGranted && settings.AutoPlanTodayEnabled {
		_, err := s.queue(s.ctx, entry.ProjectID, entry.Date, model.AutoToday, time.Unix(0, entry.Due))
		if err != nil {
			switch model.PublicError(err).Code {
			case model.NoTodos, model.Canceled, model.ConsentRequired, model.NotFound:
			default:
				return
			}
		}
	}
	_ = s.store.RemoveTodayDispatch(s.ctx, entry)
}
