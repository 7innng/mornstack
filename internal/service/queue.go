package service

import (
	"context"
	"strings"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func (s *Service) GetQueueSnapshot() (model.QueueSnapshot, error) {
	s.mu.Lock()
	var active *model.QueueItem
	if s.activeItem != nil {
		cp := *s.activeItem
		active = &cp
	}
	pendingRuns := make([]model.PlanRun, 0, len(s.pending))
	for _, j := range s.pending {
		if j.superseded || j.ctx.Err() != nil {
			continue
		}
		pendingRuns = append(pendingRuns, j.run)
	}
	urgentProfile := s.urgentProfileID
	urgentPlan := s.urgentPlanID
	closed := s.closed
	s.mu.Unlock()

	if closed {
		return model.QueueSnapshot{Items: []model.QueueItem{}}, nil
	}

	settings, err := s.GetSettings()
	if err != nil {
		return model.QueueSnapshot{Active: active, Items: []model.QueueItem{}}, public(err)
	}
	projects, err := s.store.ListProjects(s.ctx)
	if err != nil {
		return model.QueueSnapshot{Active: active, Items: []model.QueueItem{}}, public(err)
	}
	projectName := make(map[string]string, len(projects))
	for _, p := range projects {
		projectName[p.ID] = p.Name
	}

	routes, _ := s.store.ListPendingRoutes(s.ctx)
	profiles, _ := s.store.ListPendingProfiles(s.ctx)
	dispatches, _ := s.store.ListTodayDispatches(s.ctx)

	activeID := ""
	if active != nil {
		activeID = active.ID
	}

	var urgentItems []model.QueueItem
	var routeItems []model.QueueItem
	var manualPlanItems []model.QueueItem
	var profileItems []model.QueueItem
	var nightlyPlanItems []model.QueueItem
	var delayItems []model.QueueItem

	for _, todo := range routes {
		itemID := "route:" + todo.ID
		if itemID == activeID {
			continue
		}
		routeItems = append(routeItems, model.QueueItem{
			ID:         itemID,
			Kind:       model.QueueRoute,
			State:      model.QueueQueued,
			Title:      todoQueueTitle(todo),
			TargetDate: todo.TargetDate,
			CanRunNow:  false,
			CanCancel:  false,
		})
	}

	for _, run := range pendingRuns {
		itemID := "plan:" + run.ID
		if itemID == activeID {
			continue
		}
		name := projectName[run.ProjectID]
		if name == "" {
			name = "项目"
		}
		isUrgent := urgentPlan != "" && run.ID == urgentPlan
		item := model.QueueItem{
			ID:          itemID,
			Kind:        model.QueuePlan,
			State:       model.QueueQueued,
			Title:       name,
			ProjectID:   run.ProjectID,
			TargetDate:  run.TargetDate,
			Trigger:     run.Trigger,
			Prioritized: isUrgent,
			CanRunNow:   !isUrgent,
			CanCancel:   true,
		}
		if isUrgent {
			urgentItems = append(urgentItems, item)
		} else if run.Trigger == model.Nightly {
			nightlyPlanItems = append(nightlyPlanItems, item)
		} else {
			manualPlanItems = append(manualPlanItems, item)
		}
	}

	for _, prof := range profiles {
		itemID := "profile:" + prof.ProjectID
		if itemID == activeID {
			continue
		}
		state := model.QueueQueued
		blockedReason := ""
		if !settings.ConsentGranted {
			state = model.QueueBlocked
			blockedReason = string(model.ConsentRequired)
		}
		isUrgent := urgentProfile != "" && prof.ProjectID == urgentProfile && state == model.QueueQueued
		item := model.QueueItem{
			ID:            itemID,
			Kind:          model.QueueProfile,
			State:         state,
			Title:         prof.ProjectName,
			ProjectID:     prof.ProjectID,
			BlockedReason: blockedReason,
			Prioritized:   isUrgent,
			CanRunNow:     state == model.QueueBlocked || !isUrgent,
			CanCancel:     false,
		}
		if isUrgent {
			urgentItems = append(urgentItems, item)
		} else {
			profileItems = append(profileItems, item)
		}
	}

	for _, d := range dispatches {
		itemID := string(model.QueueTodayDelay) + ":" + d.ProjectID
		if itemID == activeID {
			continue
		}
		due := time.Unix(0, d.Due)
		state := model.QueueWaiting
		blockedReason := ""
		if !settings.ConsentGranted {
			state = model.QueueBlocked
			blockedReason = string(model.ConsentRequired)
		}
		delayItems = append(delayItems, model.QueueItem{
			ID:            itemID,
			Kind:          model.QueueTodayDelay,
			State:         state,
			Title:         d.ProjectName,
			ProjectID:     d.ProjectID,
			TargetDate:    d.Date,
			Trigger:       model.AutoToday,
			DueAt:         &due,
			BlockedReason: blockedReason,
			CanRunNow:     true,
			CanCancel:     true,
		})
	}

	items := make([]model.QueueItem, 0,
		len(urgentItems)+len(routeItems)+len(manualPlanItems)+len(profileItems)+len(nightlyPlanItems)+len(delayItems))
	items = append(items, urgentItems...)
	items = append(items, routeItems...)
	items = append(items, manualPlanItems...)
	items = append(items, profileItems...)
	items = append(items, nightlyPlanItems...)
	items = append(items, delayItems...)

	return model.QueueSnapshot{Active: active, Items: items}, nil
}

func (s *Service) RunQueueItemNow(ctx context.Context, itemID string) (model.QueueSnapshot, error) {
	kind, target, ok := strings.Cut(itemID, ":")
	if !ok || target == "" {
		return model.QueueSnapshot{}, model.NewError(model.InvalidInput, "Invalid queue item.")
	}

	switch model.QueueItemKind(kind) {
	case model.QueueProfile:
		settings, err := s.GetSettings()
		if err != nil {
			return model.QueueSnapshot{}, err
		}
		if !settings.ConsentGranted {
			return model.QueueSnapshot{}, model.NewError(model.ConsentRequired, "Confirm what data is sent before profiling.")
		}
		profile, err := s.store.RefreshProjectProfile(ctx, target)
		if err != nil {
			return model.QueueSnapshot{}, public(err)
		}
		s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: target, Profile: profile})
		s.mu.Lock()
		s.urgentProfileID = target
		s.urgentPlanID = ""
		s.mu.Unlock()
		s.signalWork()
		s.emitQueue()
		return s.GetQueueSnapshot()

	case model.QueuePlan:
		s.mu.Lock()
		for i, j := range s.pending {
			if j.run.ID == target {
				if i > 0 {
					copy(s.pending[1:i+1], s.pending[0:i])
					s.pending[0] = j
				}
				s.urgentPlanID = target
				s.urgentProfileID = ""
				break
			}
		}
		s.mu.Unlock()
		s.signalWork()
		s.emitQueue()
		return s.GetQueueSnapshot()

	case model.QueueTodayDelay, "today":
		settings, err := s.GetSettings()
		if err != nil {
			return model.QueueSnapshot{}, err
		}
		if !settings.ConsentGranted {
			return model.QueueSnapshot{}, model.NewError(model.ConsentRequired, "Confirm what data is sent before planning.")
		}
		entry, found, err := s.store.TakeTodayDispatch(ctx, target)
		if err != nil {
			return model.QueueSnapshot{}, public(err)
		}
		if found {
			run, err := s.queue(ctx, entry.ProjectID, entry.Date, model.Manual, time.Time{})
			if err != nil {
				return model.QueueSnapshot{}, public(err)
			}
			s.mu.Lock()
			for i, j := range s.pending {
				if j.run.ID == run.ID {
					if i > 0 {
						copy(s.pending[1:i+1], s.pending[0:i])
						s.pending[0] = j
					}
					s.urgentPlanID = run.ID
					s.urgentProfileID = ""
					break
				}
			}
			s.mu.Unlock()
			s.signalWork()
		}
		s.emitQueue()
		return s.GetQueueSnapshot()

	case model.QueueRoute:
		s.signalWork()
		s.emitQueue()
		return s.GetQueueSnapshot()

	default:
		return model.QueueSnapshot{}, model.NewError(model.InvalidInput, "Unknown queue item kind.")
	}
}

func (s *Service) CancelQueueItem(itemID string) (model.QueueSnapshot, error) {
	kind, target, ok := strings.Cut(itemID, ":")
	if !ok || target == "" {
		return model.QueueSnapshot{}, model.NewError(model.InvalidInput, "Invalid queue item.")
	}

	switch model.QueueItemKind(kind) {
	case model.QueuePlan:
		if err := s.CancelRun(target); err != nil {
			if model.PublicError(err).Code != model.NotFound {
				return model.QueueSnapshot{}, err
			}
		}
		s.mu.Lock()
		if s.urgentPlanID == target {
			s.urgentPlanID = ""
		}
		s.mu.Unlock()
		s.signalWork()
		s.emitQueue()
		return s.GetQueueSnapshot()

	case model.QueueProfile:
		s.mu.Lock()
		if s.activeItem != nil && s.activeItem.ID == itemID && s.backgroundCancel != nil {
			s.backgroundCancel()
		}
		if s.urgentProfileID == target {
			s.urgentProfileID = ""
		}
		s.mu.Unlock()
		s.emitQueue()
		return s.GetQueueSnapshot()

	case model.QueueRoute:
		s.mu.Lock()
		if s.activeItem != nil && s.activeItem.ID == itemID && s.backgroundCancel != nil {
			s.backgroundCancel()
		}
		s.mu.Unlock()
		s.emitQueue()
		return s.GetQueueSnapshot()

	case model.QueueTaskQA:
		s.mu.Lock()
		if s.activeItem != nil && s.activeItem.ID == itemID && s.taskQACancel != nil {
			s.taskQACancel()
		}
		s.mu.Unlock()
		s.emitQueue()
		return s.GetQueueSnapshot()

	case model.QueueTodayDelay, "today":
		_, _, err := s.store.TakeTodayDispatch(s.ctx, target)
		if err != nil {
			return model.QueueSnapshot{}, public(err)
		}
		s.emitQueue()
		return s.GetQueueSnapshot()

	default:
		return model.QueueSnapshot{}, model.NewError(model.InvalidInput, "Unknown queue item kind.")
	}
}

func (s *Service) emitQueue() {
	if s.emit == nil {
		return
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	snap, err := s.GetQueueSnapshot()
	if err == nil {
		s.send(QueueUpdated, snap)
	}
}

func (s *Service) setActiveItem(item *model.QueueItem) {
	s.mu.Lock()
	s.activeItem = item
	s.mu.Unlock()
}

func (s *Service) updateActiveProgress(itemID, stage, detail string, stepCount, filesRead int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeItem == nil || s.activeItem.ID != itemID {
		return false
	}
	changed := false
	if stage != "" && s.activeItem.Stage != stage {
		s.activeItem.Stage = stage
		changed = true
	}
	if detail != "" && s.activeItem.Detail != detail {
		s.activeItem.Detail = detail
		changed = true
	}
	if stepCount > s.activeItem.StepCount {
		s.activeItem.StepCount = stepCount
		changed = true
	}
	if filesRead > s.activeItem.FilesRead {
		s.activeItem.FilesRead = filesRead
		changed = true
	}
	return changed
}

func todoQueueTitle(todo model.TodoItem) string {
	for _, line := range strings.Split(todo.Text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			runes := []rune(trimmed)
			if len(runes) > 28 {
				return string(runes[:28]) + "…"
			}
			return trimmed
		}
	}
	if len(todo.Images) > 0 {
		return "截图素材"
	}
	return "新素材"
}
