package service

import (
	"github.com/7innng/mornstack/internal/model"
)

// GetStorageStats reports local database & screenshot archive usage plus how
// many historical records are older than retentionDays (strictly before today).
func (s *Service) GetStorageStats(retentionDays int) (model.StorageStats, error) {
	if retentionDays < 1 {
		retentionDays = 30
	}
	cutoff := s.now().AddDate(0, 0, -retentionDays).Format(model.DateLayout)
	counts, err := s.store.CountHistoryBefore(s.ctx, cutoff)
	if err != nil {
		return model.StorageStats{}, public(err)
	}
	imgCount, imgBytes, err := s.archive.Stats()
	if err != nil {
		return model.StorageStats{}, public(err)
	}
	return model.StorageStats{
		DatabaseBytes: s.store.DatabaseBytes(),
		ImageCount:    imgCount,
		ImageBytes:    imgBytes,
		OldTodoCount:  counts.Todos,
		OldPlanCount:  counts.Plans,
		OldRunCount:   counts.Runs,
	}, nil
}

// CleanupHistory deletes historical todos, plans, and runs strictly older than
// retentionDays (minimum 1 day so today and future dates are never touched),
// compacts SQLite, and reclaims unreferenced screenshots.
func (s *Service) CleanupHistory(retentionDays int) (model.CleanupResult, error) {
	if retentionDays < 1 {
		return model.CleanupResult{}, model.NewError(model.InvalidInput, "Retention must be at least 1 day.")
	}
	cutoff := s.now().AddDate(0, 0, -retentionDays).Format(model.DateLayout)

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.active) != 0 || s.routingActive {
		return model.CleanupResult{}, model.NewError(model.Conflict, "Wait for active background jobs to finish before cleaning up history.")
	}

	_, beforeImgBytes, _ := s.archive.Stats()
	beforeTotal := s.store.DatabaseBytes() + beforeImgBytes

	deleted, err := s.store.CleanupHistoryBefore(s.ctx, cutoff)
	if err != nil {
		return model.CleanupResult{}, public(err)
	}
	s.collect()

	_, afterImgBytes, _ := s.archive.Stats()
	afterTotal := s.store.DatabaseBytes() + afterImgBytes
	reclaimed := max(int64(0), beforeTotal-afterTotal)

	return model.CleanupResult{
		DeletedTodos:   deleted.Todos,
		DeletedPlans:   deleted.Plans,
		DeletedRuns:    deleted.Runs,
		ReclaimedBytes: reclaimed,
	}, nil
}
