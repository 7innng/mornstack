package service

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

func (s *Service) GetProjectProfile(projectID string) (model.ProjectProfile, error) {
	profile, err := s.store.GetProjectProfile(s.ctx, projectID)
	if err != nil {
		return profile, public(err)
	}
	return s.enrichProfile(projectID, profile), nil
}

func (s *Service) RefreshProjectProfile(ctx context.Context, projectID string) (model.ProjectProfile, error) {
	profile, err := s.store.RefreshProjectProfile(ctx, projectID)
	if err == nil {
		profile = s.enrichProfile(projectID, profile)
		s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: projectID, Profile: profile})
		s.signalWork()
		s.emitQueue()
	}
	return profile, public(err)
}

func (s *Service) UpdateProjectHints(projectID string, input model.ProjectHintsInput) (model.ProjectProfile, error) {
	hints, err := normalizeHints(input)
	if err != nil {
		return model.ProjectProfile{}, err
	}
	profile, err := s.store.UpdateProjectHints(s.ctx, projectID, hints)
	if err == nil {
		profile = s.enrichProfile(projectID, profile)
		s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: projectID, Profile: profile})
	}
	return profile, public(err)
}

func (s *Service) UpdateProjectKnowledge(projectID string, knowledge []string) (model.ProjectProfile, error) {
	if len(knowledge) > 24 {
		return model.ProjectProfile{}, model.NewError(model.InvalidInput, "Keep up to 24 learned project facts.")
	}
	cleaned := make([]string, 0, len(knowledge))
	for _, raw := range knowledge {
		fact := truncateUTF8Bytes(strings.TrimSpace(raw), 240)
		if fact != "" {
			cleaned = append(cleaned, fact)
		}
	}
	profile, err := s.store.UpdateProjectKnowledge(s.ctx, projectID, cleaned)
	if err == nil {
		profile = s.enrichProfile(projectID, profile)
		s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: projectID, Profile: profile})
	}
	return profile, public(err)
}

// AppendProjectMemory appends a durable project convention/rule into the
// project's notes and resets today's organized marker so the next planning run
// automatically deduplicates and categorizes it.
func (s *Service) AppendProjectMemory(projectID, rule string) (model.ProjectProfile, error) {
	trimmed := strings.TrimSpace(rule)
	if trimmed == "" {
		return model.ProjectProfile{}, model.NewError(model.InvalidInput, "Memory note cannot be empty.")
	}
	current, err := s.store.GetProjectProfile(s.ctx, projectID)
	if err != nil {
		return model.ProjectProfile{}, public(err)
	}
	line := "- " + trimmed
	nextNotes := line
	if strings.TrimSpace(current.Notes) != "" {
		if strings.Contains(current.Notes, trimmed) {
			return s.enrichProfile(projectID, current), nil
		}
		nextNotes = strings.TrimRight(current.Notes, "\n") + "\n" + line
	}
	nextNotes = truncateUTF8Bytes(nextNotes, maxProjectNotesBytes)
	profile, err := s.store.SetProjectNotesPendingOrganize(s.ctx, projectID, nextNotes)
	if err != nil {
		return model.ProjectProfile{}, public(err)
	}
	profile = s.enrichProfile(projectID, profile)
	s.send(ProjectProfile, model.ProjectProfileEvent{ProjectID: projectID, Profile: profile})
	return profile, nil
}

func (s *Service) enrichProfile(projectID string, profile model.ProjectProfile) model.ProjectProfile {
	if profile.Status != model.ProfileReady || profile.ProfiledCommit == "" {
		return profile
	}
	project, err := s.store.GetProject(s.ctx, projectID)
	if err == nil {
		head := readGitHead(project.Path)
		profile.Stale = head != "" && head != profile.ProfiledCommit
	}
	return profile
}

// readGitHead reads the current repository HEAD commit hash directly from .git
// without spawning a subprocess. Returns "" for non-git directories or errors.
func readGitHead(projectPath string) string {
	gitDir := resolveGitDir(projectPath)
	if gitDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(head, "ref:") {
		if len(head) >= 7 && len(head) <= 64 {
			return head
		}
		return ""
	}
	ref := strings.TrimSpace(strings.TrimPrefix(head, "ref:"))
	if ref == "" || strings.Contains(ref, "..") {
		return ""
	}
	if commit, err := os.ReadFile(filepath.Join(gitDir, filepath.FromSlash(ref))); err == nil {
		if hash := strings.TrimSpace(string(commit)); len(hash) >= 7 {
			return hash
		}
	}
	// Fallback: look up in packed-refs (also check common dir for worktrees).
	for _, base := range []string{gitDir, readGitCommonDir(gitDir)} {
		if base == "" {
			continue
		}
		if hash := lookupPackedRef(filepath.Join(base, "packed-refs"), ref); hash != "" {
			return hash
		}
	}
	return ""
}

func resolveGitDir(dir string) string {
	dotGit := filepath.Join(dir, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		return dotGit
	}
	// Worktree / submodule: .git is a file containing "gitdir: <path>".
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(line, "gitdir:") {
		return ""
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	return filepath.Clean(target)
}

func readGitCommonDir(gitDir string) string {
	raw, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return ""
	}
	rel := strings.TrimSpace(string(raw))
	if rel == "" {
		return ""
	}
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel)
	}
	return filepath.Clean(filepath.Join(gitDir, rel))
}

func lookupPackedRef(path, ref string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "^") {
			continue
		}
		hash, name, ok := strings.Cut(line, " ")
		if ok && name == ref && len(hash) >= 7 {
			return hash
		}
	}
	return ""
}
