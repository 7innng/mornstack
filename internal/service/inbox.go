package service

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/7innng/mornstack/internal/model"
)

func (s *Service) ListTodosByDate(targetDate, projectID string) ([]model.TodoItem, error) {
	if err := model.CheckDate(targetDate); err != nil {
		return nil, err
	}
	items, err := s.store.ListTodosByDate(s.ctx, targetDate, projectID)
	return items, public(err)
}

func (s *Service) ListNeedsConfirmationTodos() ([]model.TodoItem, error) {
	items, err := s.store.ListNeedsConfirmationTodos(s.ctx)
	return items, public(err)
}

func (s *Service) AssignTodoProject(todoID, projectID, addAliasHint string) (model.TodoItem, error) {
	alias, err := cleanAlias(addAliasHint)
	if err != nil {
		return model.TodoItem{}, err
	}
	now := s.now()
	s.mu.Lock()
	item, profile, err := s.store.AssignTodoProject(s.ctx, todoID, projectID, alias, now)
	if err == nil {
		if learnedKWs := extractRoutingKeywords(item.Text); len(learnedKWs) > 0 {
			if merged, changed, merr := s.store.MergeProfileLearning(s.ctx, projectID, model.ProfileLearning{
				UIKeywords: learnedKWs,
			}, now); merr == nil && changed {
				profile = &merged
			}
		}
	}
	s.mu.Unlock()
	if err != nil {
		return item, public(err)
	}
	if profile != nil {
		enriched := s.enrichProfile(projectID, *profile)
		s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: projectID, Profile: enriched})
	}
	s.send(TodoRouted, item)
	s.signalWork()
	s.emitQueue()
	return item, nil
}

// extractRoutingKeywords conservatively harvests up to 2 explicitly quoted UI
// labels (e.g. 「报价明细」, "预计毛利") from a manually assigned todo so future
// automatic routing recognizes the project without extra AI calls.
func extractRoutingKeywords(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	extractQuoted(text, func(q string) {
		if len(out) >= 2 {
			return
		}
		trimmed := strings.TrimSpace(q)
		rlen := utf8.RuneCountInString(trimmed)
		if rlen < 2 || rlen > 16 {
			return
		}
		lk := strings.ToLower(trimmed)
		if seen[lk] || chineseStopwords[trimmed] || englishStopwords[lk] {
			return
		}
		seen[lk] = true
		out = append(out, trimmed)
	})
	return out
}

func (s *Service) RetryRouteTodo(todoID string) (model.TodoItem, error) {
	s.mu.Lock()
	item, err := s.store.RetryRouteTodo(s.ctx, todoID, s.now())
	s.mu.Unlock()
	if err == nil {
		s.signalWork()
		s.emitQueue()
	}
	return item, public(err)
}

func (s *Service) ListBatchesByDate(targetDate string) ([]model.Batch, error) {
	if err := model.CheckDate(targetDate); err != nil {
		return nil, err
	}
	batches, err := s.store.ListBatchesByDate(s.ctx, targetDate)
	return batches, public(err)
}

func (s *Service) DeferTaskToDate(taskID string, input model.MoveTodoInput) (model.TodoItem, error) {
	now := s.now()
	date, err := model.ResolveDate(input.TargetDate, input.DateChoice, now)
	if err != nil {
		return model.TodoItem{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, err := s.store.DeferTaskToDate(s.ctx, taskID, date, id(), now)
	return item, public(err)
}

func cleanAlias(value string) (string, error) {
	alias := strings.TrimSpace(value)
	encoded, err := json.Marshal(alias)
	if err != nil || !utf8.ValidString(alias) || len(alias) > 48 || len(encoded) > 64 {
		return "", model.NewError(model.InvalidInput, "Project aliases must be short, readable names.")
	}
	return alias, nil
}

const maxProjectNotesBytes = 2400

func normalizeHints(input model.ProjectHintsInput) (model.ProjectHintsInput, error) {
	notes := strings.TrimSpace(input.Notes)
	if !utf8.ValidString(notes) || len(notes) > maxProjectNotesBytes || len(input.Aliases) > 16 {
		return model.ProjectHintsInput{}, model.NewError(model.InvalidInput, "Use up to 16 aliases and up to 2400 bytes of notes.")
	}
	hints := model.ProjectHintsInput{Aliases: make([]string, 0, len(input.Aliases)), Notes: notes}
	for _, value := range input.Aliases {
		alias, err := cleanAlias(value)
		if err != nil {
			return model.ProjectHintsInput{}, err
		}
		if alias != "" && !slices.ContainsFunc(hints.Aliases, func(current string) bool { return strings.EqualFold(alias, current) }) {
			hints.Aliases = append(hints.Aliases, alias)
		}
	}
	data, err := json.Marshal(hints)
	if err != nil || len(data) > 3584 {
		return model.ProjectHintsInput{}, model.NewError(model.InvalidInput, "Project hints must fit in 3.5 KiB.")
	}
	return hints, nil
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		cut = i
	}
	return strings.TrimSpace(s[:cut])
}
