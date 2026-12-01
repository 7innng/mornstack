package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func (s *Store) GetProjectProfile(ctx context.Context, id string) (model.ProjectProfile, error) {
	return projectProfile(ctx, s.db, id)
}

func projectProfile(ctx context.Context, db queryer, id string) (model.ProjectProfile, error) {
	return readOne[model.ProjectProfile](db.QueryRowContext(ctx, "SELECT payload FROM project_profiles WHERE project_id=?", id))
}

func saveProfile(ctx context.Context, tx *sql.Tx, id string, profile model.ProjectProfile) error {
	data, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO project_profiles VALUES(?,?,?)
		ON CONFLICT(project_id) DO UPDATE SET status=excluded.status,payload=excluded.payload`, id, profile.Status, data)
	return err
}

func (s *Store) RefreshProjectProfile(ctx context.Context, id string) (model.ProjectProfile, error) {
	return s.changeProfile(ctx, id, func(p *model.ProjectProfile) {
		if p.Status != model.Profiling {
			p.Status, p.Error = model.ProfilePending, nil
		}
	})
}

func (s *Store) UpdateProjectHints(ctx context.Context, id string, hints model.ProjectHintsInput) (model.ProjectProfile, error) {
	return s.changeProfile(ctx, id, func(p *model.ProjectProfile) { p.ProjectHintsInput = hints })
}

func (s *Store) SetProjectNotesPendingOrganize(ctx context.Context, id, notes string) (model.ProjectProfile, error) {
	return s.changeProfile(ctx, id, func(p *model.ProjectProfile) {
		p.Notes = notes
		p.NotesOrganizedDate = ""
	})
}

func (s *Store) UpdateProjectKnowledge(ctx context.Context, id string, knowledge []string) (model.ProjectProfile, error) {
	cleaned := make([]string, 0, len(knowledge))
	seen := make(map[string]bool, len(knowledge))
	for _, raw := range knowledge {
		fact := strings.TrimSpace(raw)
		if fact == "" {
			continue
		}
		lk := strings.ToLower(fact)
		if seen[lk] {
			continue
		}
		seen[lk] = true
		cleaned = append(cleaned, fact)
		if len(cleaned) == 24 {
			break
		}
	}
	return s.changeProfile(ctx, id, func(p *model.ProjectProfile) {
		p.Knowledge = cleaned
	})
}

// MergeProfileLearning incrementally merges newly discovered modules, UI
// keywords, and verified knowledge facts into a project's profile so it grows
// smarter across planning runs, clarifications, and routing corrections.
func (s *Store) MergeProfileLearning(ctx context.Context, id string, delta model.ProfileLearning, now time.Time) (model.ProjectProfile, bool, error) {
	var result model.ProjectProfile
	changed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = projectProfile(ctx, tx, id)
		if err != nil {
			if model.PublicError(err).Code == model.NotFound {
				return nil
			}
			return err
		}
		if mergeLearningIntoProfile(&result, delta) {
			changed = true
			result.LearningCount++
			t := now
			result.LastLearnedAt = &t
			return saveProfile(ctx, tx, id, result)
		}
		return nil
	})
	return result, changed, err
}

func mergeLearningIntoProfile(p *model.ProjectProfile, delta model.ProfileLearning) bool {
	const (
		maxModules    = 24
		maxModKWs     = 10
		maxUIKeywords = 80
		maxKnowledge  = 24
	)
	changed := false

	// 1. Merge modules (matching by normalized area or name).
	normArea := func(s string) string {
		return strings.ToLower(strings.Trim(strings.TrimSpace(s), "/"))
	}
	for _, incoming := range delta.Modules {
		name := strings.TrimSpace(incoming.Name)
		area := strings.TrimSpace(incoming.Area)
		if name == "" || area == "" {
			continue
		}
		inArea := normArea(area)
		inName := strings.ToLower(name)
		matchedIdx := -1
		for i, existing := range p.Modules {
			if (inArea != "" && normArea(existing.Area) == inArea) || strings.ToLower(strings.TrimSpace(existing.Name)) == inName {
				matchedIdx = i
				break
			}
		}
		if matchedIdx >= 0 {
			mod := &p.Modules[matchedIdx]
			// Prefer a more specific file path, or refresh file path when name matched.
			if area != mod.Area && (strings.Contains(area, ".") || !strings.Contains(mod.Area, ".")) {
				mod.Area = area
				changed = true
			}
			for _, rawKW := range incoming.Keywords {
				kw := strings.TrimSpace(rawKW)
				if kw == "" || len(mod.Keywords) >= maxModKWs {
					continue
				}
				if !slices.ContainsFunc(mod.Keywords, func(cur string) bool { return strings.EqualFold(cur, kw) }) {
					mod.Keywords = append(mod.Keywords, kw)
					changed = true
				}
			}
			continue
		}
		kws := make([]string, 0, min(len(incoming.Keywords), maxModKWs))
		for _, rawKW := range incoming.Keywords {
			kw := strings.TrimSpace(rawKW)
			if kw == "" {
				continue
			}
			if !slices.ContainsFunc(kws, func(cur string) bool { return strings.EqualFold(cur, kw) }) {
				kws = append(kws, kw)
				if len(kws) == maxModKWs {
					break
				}
			}
		}
		p.Modules = append(p.Modules, model.ProfileModule{Name: name, Area: area, Keywords: kws})
		changed = true
	}
	if len(p.Modules) > maxModules {
		p.Modules = p.Modules[len(p.Modules)-maxModules:]
	}

	// 2. Merge UI keywords (case-insensitive dedup, keep newest up to cap).
	for _, rawKW := range delta.UIKeywords {
		kw := strings.TrimSpace(rawKW)
		if kw == "" {
			continue
		}
		if !slices.ContainsFunc(p.UIKeywords, func(cur string) bool { return strings.EqualFold(cur, kw) }) {
			p.UIKeywords = append(p.UIKeywords, kw)
			changed = true
		}
	}
	if len(p.UIKeywords) > maxUIKeywords {
		p.UIKeywords = p.UIKeywords[len(p.UIKeywords)-maxUIKeywords:]
	}

	// 3. Merge durable knowledge facts (dedup by exact text or same "topic：" prefix).
	factKey := func(s string) string {
		if idx := strings.Index(s, "："); idx > 0 && idx <= 96 {
			return strings.ToLower(strings.TrimSpace(s[:idx]))
		}
		if idx := strings.Index(s, ":"); idx > 0 && idx <= 64 && !strings.Contains(s[:idx], "/") {
			return strings.ToLower(strings.TrimSpace(s[:idx]))
		}
		return ""
	}
	for _, rawFact := range delta.Knowledge {
		fact := strings.TrimSpace(rawFact)
		if fact == "" {
			continue
		}
		if slices.ContainsFunc(p.Knowledge, func(cur string) bool { return strings.EqualFold(cur, fact) }) {
			continue
		}
		prefix := factKey(fact)
		replaced := false
		if prefix != "" {
			for i, cur := range p.Knowledge {
				if factKey(cur) == prefix {
					if cur != fact {
						p.Knowledge[i] = fact
						changed = true
					}
					replaced = true
					break
				}
			}
		}
		if !replaced {
			p.Knowledge = append(p.Knowledge, fact)
			changed = true
		}
	}
	if len(p.Knowledge) > maxKnowledge {
		p.Knowledge = p.Knowledge[len(p.Knowledge)-maxKnowledge:]
	}

	return changed
}

func (s *Store) changeProfile(ctx context.Context, id string, apply func(*model.ProjectProfile)) (model.ProjectProfile, error) {
	var result model.ProjectProfile
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = projectProfile(ctx, tx, id)
		if err != nil {
			return err
		}
		apply(&result)
		return saveProfile(ctx, tx, id, result)
	})
	return result, err
}

func (s *Store) StartProfile(ctx context.Context) (model.Project, model.ProjectProfile, bool, error) {
	return s.startProfile(ctx, "")
}

func (s *Store) StartProfileByID(ctx context.Context, projectID string) (model.Project, model.ProjectProfile, bool, error) {
	return s.startProfile(ctx, projectID)
}

func (s *Store) startProfile(ctx context.Context, onlyProjectID string) (model.Project, model.ProjectProfile, bool, error) {
	var project model.Project
	var profile model.ProjectProfile
	claimed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var id string
		var err error
		if onlyProjectID != "" {
			err = tx.QueryRowContext(ctx, "SELECT project_id FROM project_profiles WHERE project_id=? AND status=?", onlyProjectID, model.ProfilePending).Scan(&id)
		} else {
			err = tx.QueryRowContext(ctx, "SELECT project_id FROM project_profiles WHERE status=? ORDER BY project_id LIMIT 1", model.ProfilePending).Scan(&id)
		}
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		project, err = readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", id))
		if err != nil {
			return err
		}
		profile, err = projectProfile(ctx, tx, id)
		if err != nil {
			return err
		}
		profile.Status = model.Profiling
		claimed = true
		return saveProfile(ctx, tx, id, profile)
	})
	return project, profile, claimed, err
}

type PendingProfile struct {
	ProjectID   string
	ProjectName string
}

func (s *Store) ListPendingProfiles(ctx context.Context) ([]PendingProfile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT projects.id, projects.name
		FROM project_profiles JOIN projects ON projects.id = project_profiles.project_id
		WHERE project_profiles.status = ?
		ORDER BY projects.id`, model.ProfilePending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]PendingProfile, 0)
	for rows.Next() {
		var item PendingProfile
		if err := rows.Scan(&item.ProjectID, &item.ProjectName); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) FinishProfile(ctx context.Context, project model.Project, content model.ProfileContent, commitHash string, failure *model.Error, now time.Time) (model.ProjectProfile, bool, error) {
	var result model.ProjectProfile
	applied := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		p, err := readOne[model.Project](tx.QueryRowContext(ctx, "SELECT payload FROM projects WHERE id=?", project.ID))
		if err != nil {
			if model.PublicError(err).Code == model.NotFound {
				return nil
			}
			return err
		}
		result, err = projectProfile(ctx, tx, p.ID)
		if err != nil || p.Path != project.Path || result.Status != model.Profiling {
			return err
		}
		if failure == nil {
			result.Summary = content.Summary
			result.TechStack = content.TechStack
			// Merge fresh discoveries on top of previously learned modules/UI keywords
			// so re-analysis refreshes stale paths while keeping accumulated knowledge.
			mergeLearningIntoProfile(&result, model.ProfileLearning{
				Modules:    content.Modules,
				UIKeywords: content.UIKeywords,
			})
			result.ProfiledAt = &now
			result.ProfiledCommit = commitHash
			result.Stale = false
			result.Status = model.ProfileReady
		} else {
			result.Status = model.ProfileFailed
		}
		result.Error = failure
		applied = true
		return saveProfile(ctx, tx, p.ID, result)
	})
	return result, applied, err
}

func (s *Store) UpdateOrganizedNotes(ctx context.Context, id, originalNotes, notes, organizedDate string) (model.ProjectProfile, bool, error) {
	var result model.ProjectProfile
	changed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = projectProfile(ctx, tx, id)
		if err != nil {
			if model.PublicError(err).Code == model.NotFound {
				return nil
			}
			return err
		}
		if result.Notes != originalNotes {
			return nil
		}
		if notes != "" && result.Notes != notes {
			result.Notes = notes
			changed = true
		}
		if organizedDate != "" && result.NotesOrganizedDate != organizedDate {
			result.NotesOrganizedDate = organizedDate
			changed = true
		}
		if !changed {
			return nil
		}
		return saveProfile(ctx, tx, id, result)
	})
	return result, changed, err
}

func (s *Store) RoutingProfiles(ctx context.Context, limit int) ([]model.RoutingProfile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT projects.id,projects.name,project_profiles.payload
		FROM projects JOIN project_profiles ON project_profiles.project_id=projects.id
		ORDER BY projects.name COLLATE NOCASE,projects.id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	profiles := make([]model.RoutingProfile, 0)
	for rows.Next() {
		var profile model.RoutingProfile
		var data []byte
		if err := rows.Scan(&profile.ProjectID, &profile.ProjectName, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &profile.Profile); err != nil {
			return nil, err
		}
		profiles = append(profiles, profile)
	}
	return profiles, rows.Err()
}

func (s *Store) RecoverBackground(ctx context.Context) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE todos SET assignment_status=?,row_version=row_version+1,
			payload=json_set(CAST(payload AS TEXT),'$.assignmentStatus',?) WHERE assignment_status=?`,
			model.Unassigned, model.Unassigned, model.Routing); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE project_profiles SET status=?,
			payload=json_set(CAST(payload AS TEXT),'$.status',?) WHERE status=?`,
			model.ProfilePending, model.ProfilePending, model.Profiling)
		return err
	})
}

func appendAlias(ctx context.Context, tx *sql.Tx, id, alias string) (model.ProjectProfile, error) {
	profile, err := projectProfile(ctx, tx, id)
	if err != nil {
		return profile, err
	}
	if !slices.ContainsFunc(profile.Aliases, func(current string) bool { return strings.EqualFold(alias, current) }) {
		if len(profile.Aliases) >= 16 {
			return profile, model.NewError(model.InvalidInput, "Remove an existing project alias before adding another.")
		}
		profile.Aliases = append(profile.Aliases, alias)
	}
	return profile, saveProfile(ctx, tx, id, profile)
}
