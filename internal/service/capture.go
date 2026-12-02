package service

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/7innng/mornstack/internal/media"
	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
)

func (s *Service) ListProjects() ([]model.Project, error) {
	projects, err := s.store.ListProjects(s.ctx)
	return projects, public(err)
}

func (s *Service) CreateProject(input model.ProjectInput) (model.Project, error) {
	checked, err := s.projectInput(input)
	if err != nil {
		return model.Project{}, err
	}
	now := s.now()
	project := model.Project{ID: id(), Name: checked.Name, Path: checked.Path, PRMode: checked.PRMode, CreatedAt: now, UpdatedAt: now}
	if err := s.store.CreateProject(s.ctx, project); err != nil {
		return model.Project{}, public(err)
	}
	s.signalWork()
	s.emitQueue()
	return project, nil
}

func (s *Service) SetProjectPRMode(projectID string, enabled bool) (model.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	project, err := s.store.SetProjectPRMode(s.ctx, projectID, enabled, s.now())
	if err == nil {
		s.send(ProjectUpdated, project)
	}
	return project, public(err)
}

func (s *Service) UpdateProject(projectID string, input model.ProjectInput) (model.Project, error) {
	checked, err := s.projectInput(input)
	if err != nil {
		return model.Project{}, err
	}
	changed := false
	defer func() {
		if changed {
			s.emitQueue()
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	project, err := s.store.UpdateProject(s.ctx, projectID, checked, s.now())
	if err == nil {
		changed = true
		s.signalWork()
	}
	return project, public(err)
}

func (s *Service) DeleteProject(projectID string) error {
	deleted := false
	defer func() {
		if deleted {
			s.emitQueue()
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.active {
		if job.run.ProjectID == projectID {
			return model.NewError(model.Conflict, "Cancel the active planning run before deleting this project.")
		}
	}
	if err := s.store.DeleteProject(s.ctx, projectID); err != nil {
		return public(err)
	}
	deleted = true
	s.collect()
	return nil
}

func (s *Service) projectInput(input model.ProjectInput) (model.ProjectInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 512 || !utf8.ValidString(input.Name) || !filepath.IsAbs(input.Path) {
		return model.ProjectInput{}, model.NewError(model.InvalidInput, "Enter a project name and an absolute folder path.")
	}
	path, err := filepath.EvalSymlinks(input.Path)
	if err != nil {
		return model.ProjectInput{}, model.NewError(model.InvalidInput, "The selected project folder is not accessible.")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() || path == string(filepath.Separator) {
		return model.ProjectInput{}, model.NewError(model.InvalidInput, "Select an existing project directory.")
	}
	if containsPath(path, s.dataDir) || containsPath(s.dataDir, path) {
		return model.ProjectInput{}, model.NewError(model.InvalidInput, "Choose a project directory separate from Mornstack's private data.")
	}
	input.Path = path
	return input, nil
}

func containsPath(root, child string) bool {
	relative, err := filepath.Rel(root, child)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func (s *Service) ListTodos(projectID, targetDate string) ([]model.TodoItem, error) {
	if err := model.CheckDate(targetDate); err != nil {
		return nil, err
	}
	items, err := s.store.ListTodos(s.ctx, projectID, targetDate)
	return items, public(err)
}

func (s *Service) AddTodo(input model.AddTodoInput) (model.TodoItem, error) {
	now := s.now()
	date, err := model.ResolveDate(input.TargetDate, input.DateChoice, now)
	if err != nil {
		return model.TodoItem{}, err
	}
	if err := todoContent(input.Text, len(input.Images)); err != nil {
		return model.TodoItem{}, err
	}
	var targetTaskIDs []string
	if len(input.TargetTaskIDs) > 0 {
		if strings.TrimSpace(input.ProjectID) == "" {
			return model.TodoItem{}, model.NewError(model.InvalidInput, "Select the task's project before targeting a task.")
		}
		seen := make(map[string]bool, len(input.TargetTaskIDs))
		for _, tid := range input.TargetTaskIDs {
			tid = strings.TrimSpace(tid)
			if tid != "" && !seen[tid] {
				seen[tid] = true
				targetTaskIDs = append(targetTaskIDs, tid)
			}
		}
		if len(targetTaskIDs) > 0 {
			if _, _, _, _, err := s.store.ValidateUnfinishedTargets(s.ctx, input.ProjectID, date, targetTaskIDs); err != nil {
				return model.TodoItem{}, public(err)
			}
		}
	}
	queued := false
	var local *model.TodoItem
	defer func() {
		if local != nil {
			s.send(TodoRouted, *local)
		}
		if queued {
			s.emitQueue()
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	images, err := s.archive.SaveImages(nil, input.Images)
	if err != nil {
		s.collect()
		return model.TodoItem{}, public(err)
	}
	item := model.TodoItem{
		ID: id(), ProjectID: input.ProjectID, TargetDate: date, Text: input.Text,
		Images: images, TargetTaskIDs: targetTaskIDs, CreatedAt: now, UpdatedAt: now,
	}
	item, err = s.store.CaptureTodo(s.ctx, item)
	if err != nil {
		s.collect()
		return model.TodoItem{}, public(err)
	}
	if input.ProjectID == "" && item.AssignmentStatus != model.Unassigned {
		local = &item
	}
	queued = true
	s.signalWork()
	return item, nil
}

func (s *Service) UpdateTodo(todoID string, input model.UpdateTodoInput) (model.TodoItem, error) {
	if err := todoContent(input.Text, len(input.RetainedImageIDs)+len(input.Images)); err != nil {
		return model.TodoItem{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.store.GetTodo(s.ctx, todoID)
	if err != nil {
		return model.TodoItem{}, public(err)
	}
	existing := make(map[string]model.Image, len(current.Images))
	for _, image := range current.Images {
		existing[image.ID] = image
	}
	retained := make([]model.Image, 0, len(input.RetainedImageIDs))
	for _, imageID := range input.RetainedImageIDs {
		image, ok := existing[imageID]
		if !ok {
			return model.TodoItem{}, model.NewError(model.InvalidInput, "A retained screenshot is not attached to this todo.")
		}
		retained = append(retained, image)
		delete(existing, imageID)
	}
	images, err := s.archive.SaveImages(retained, input.Images)
	if err != nil {
		s.collect()
		return model.TodoItem{}, public(err)
	}
	item, err := s.store.UpdateTodo(s.ctx, todoID, input.Text, images, s.now())
	if err == nil {
		s.signalWork()
	}
	s.collect()
	return item, public(err)
}

func (s *Service) MoveTodoDate(todoID string, input model.MoveTodoInput) (model.TodoItem, error) {
	now := s.now()
	date, err := model.ResolveDate(input.TargetDate, input.DateChoice, now)
	if err != nil {
		return model.TodoItem{}, err
	}
	s.mu.Lock()
	item, err := s.store.MoveTodo(s.ctx, todoID, date, now)
	s.mu.Unlock()
	if err == nil {
		s.signalWork()
		s.emitQueue()
	}
	return item, public(err)
}

func (s *Service) DeleteTodo(todoID string) error {
	s.mu.Lock()
	err := s.store.DeleteTodo(s.ctx, todoID)
	if err == nil {
		s.collect()
	}
	s.mu.Unlock()
	if err != nil {
		return public(err)
	}
	s.signalWork()
	s.emitQueue()
	return nil
}

func (s *Service) GetImage(imageID string) (model.ImageData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	image, err := s.store.Image(s.ctx, imageID)
	if err != nil {
		return model.ImageData{}, public(err)
	}
	data, err := s.archive.Base64(image)
	return data, public(err)
}

func todoContent(text string, nImages int) error {
	if len(text) > planner.MaxTodoTextBytes || nImages > media.MaxImagesPerTodo {
		return model.NewError(model.InputTooLarge, "A todo can contain up to 48 KiB of text and 16 screenshots.")
	}
	if !utf8.ValidString(text) || strings.TrimSpace(text) == "" && nImages == 0 {
		return model.NewError(model.InvalidInput, "Add text or at least one screenshot.")
	}
	return nil
}

func id() string {
	var random [16]byte
	rand.Read(random[:])
	return hex.EncodeToString(random[:])
}
