package service

import (
	"context"
	"strings"
	"time"

	"github.com/7innng/mornstack/internal/credentials"
	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/planner"
	"github.com/7innng/mornstack/internal/scheduler"
	"github.com/7innng/mornstack/internal/store"
)

func (s *Service) GetSettings() (model.Settings, error) {
	record, err := s.store.GetSettings(s.ctx)
	return record.Settings, public(err)
}

func (s *Service) UpdateSettings(input model.SettingsInput) (model.Settings, error) {
	next := input.Settings
	if err := planner.NormalizeConnection(&next); err != nil {
		return model.Settings{}, err
	}
	if err := validateDraftKey(input); err != nil {
		return model.Settings{}, err
	}
	if _, _, err := scheduler.ParseClock(next.NightlyTime); err != nil {
		return model.Settings{}, err
	}

	updated := false
	defer func() {
		if updated {
			s.emitQueue()
		}
	}()
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	record, err := s.store.GetSettings(s.ctx)
	if err != nil {
		return model.Settings{}, public(err)
	}
	previous := record.Settings
	toggles := input.WithPreviousToggles(previous)
	next.AutoRouteEnabled, next.AutoPlanTodayEnabled = toggles.AutoRouteEnabled, toggles.AutoPlanTodayEnabled
	if next.ConsentGranted && (!previous.ConsentGranted || previous.ConnectionMode != next.ConnectionMode || (next.ConnectionMode.UsesProviderEndpoint() && previous.BaseURL != next.BaseURL)) && !input.ConfirmDataTransfer {
		return model.Settings{}, model.NewError(model.ConsentRequired, "Confirm what data is sent to the selected service.")
	}
	if !next.ConnectionMode.UsesProviderEndpoint() {
		next.BaseURL, next.ContextWindow = previous.BaseURL, previous.ContextWindow
	}
	next.HasAPIKey = previous.HasAPIKey && previous.BaseURL == next.BaseURL
	if input.RemoveAPIKey && next.HasAPIKey {
		if err := credentials.Remove(next.BaseURL); err != nil {
			return model.Settings{}, err
		}
		next.HasAPIKey = false
	}
	if input.APIKey != "" {
		if err := credentials.Save(next.BaseURL, input.APIKey); err != nil {
			return model.Settings{}, err
		}
		next.HasAPIKey = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !next.NightlyEnabled || !next.ConsentGranted {
		record.NightlySince = time.Time{}
	} else if !previous.ConsentGranted || !previous.NightlyEnabled || previous.NightlyTime != next.NightlyTime {
		record.NightlySince = s.now()
	}
	if err := s.store.SetSettings(s.ctx, store.SettingsRecord{Settings: next, NightlySince: record.NightlySince}); err != nil {
		return model.Settings{}, public(err)
	}
	routeChanged := previous.ConnectionMode != next.ConnectionMode || previous.Model != next.Model || previous.CodexPath != next.CodexPath || previous.BaseURL != next.BaseURL || previous.ProxyMode != next.ProxyMode || previous.ProxyURL != next.ProxyURL || previous.ContextWindow != next.ContextWindow || input.APIKey != "" || input.RemoveAPIKey
	if (!next.ConsentGranted || routeChanged || (previous.AutoRouteEnabled && !next.AutoRouteEnabled)) && s.backgroundCancel != nil {
		s.backgroundCancel()
	}
	if !next.ConsentGranted || routeChanged {
		if s.taskQACancel != nil {
			s.taskQACancel()
		}
		for _, job := range s.active {
			job.cancel()
		}
	}
	updated = true
	s.signalWork()
	return next, nil
}

func (s *Service) DetectCodexRuntime() (model.Runtime, error) {
	settings, err := s.GetSettings()
	if err != nil {
		return model.Runtime{}, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 45*time.Second)
	defer cancel()
	release, err := s.claimRuntime()
	if err != nil {
		return model.Runtime{}, public(err)
	}
	defer release()
	result, err := s.planner.DetectCodex(ctx, settings.CodexPath)
	return result, public(err)
}

func (s *Service) DetectMagpie() (model.Gateway, error) {
	ctx, cancel := context.WithTimeout(s.ctx, 7*time.Second)
	defer cancel()
	gateway, err := s.planner.DetectMagpie(ctx)
	return gateway, public(err)
}

func (s *Service) GetCodexAuthStatus() (model.AuthStatus, error) {
	checker, ok := s.planner.(interface {
		CheckAuth(context.Context, model.Settings) (model.AuthStatus, error)
	})
	if !ok {
		return model.AuthStatus{Source: "none"}, nil
	}
	settings, err := s.GetSettings()
	if err != nil {
		return model.AuthStatus{}, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	release, err := s.claimRuntime()
	if err != nil {
		return model.AuthStatus{}, public(err)
	}
	defer release()
	status, err := checker.CheckAuth(ctx, settings)
	return status, public(err)
}

func (s *Service) ListDirectModels() ([]model.ModelOption, error) {
	lister, ok := s.planner.(interface {
		ListModels(context.Context, model.Settings) ([]model.ModelOption, error)
	})
	if !ok {
		return []model.ModelOption{}, nil
	}
	settings, err := s.GetSettings()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	release, err := s.claimRuntime()
	if err != nil {
		return nil, public(err)
	}
	defer release()
	models, err := lister.ListModels(ctx, settings)
	return models, public(err)
}

func (s *Service) StartCodexLogin(ctx context.Context) (model.LoginStatus, error) {
	release, err := s.claimRuntime()
	if err != nil {
		return model.LoginStatus{}, err
	}
	defer release()
	settings, err := s.GetSettings()
	if err != nil {
		return model.LoginStatus{}, err
	}
	connCtx, cancel := s.linkedContext(ctx, 12*time.Minute)
	defer cancel()
	s.send(LoginStatus, model.LoginStatus{State: "starting"})
	result, err := s.planner.StartLogin(connCtx, settings, func(status model.LoginStatus) {
		s.send(LoginStatus, status)
	})
	if err != nil {
		s.send(LoginStatus, model.LoginStatus{State: "failed", Error: model.PublicError(err)})
		return model.LoginStatus{}, public(err)
	}
	s.send(LoginStatus, result)
	return result, nil
}

func (s *Service) TestPlannerConnection(ctx context.Context) (model.Runtime, error) {
	release, err := s.claimRuntime()
	if err != nil {
		return model.Runtime{}, err
	}
	defer release()
	settings, err := s.GetSettings()
	if err != nil {
		return model.Runtime{}, err
	}
	connCtx, cancel := s.linkedContext(ctx, 5*time.Minute)
	defer cancel()
	result, err := s.planner.TestConnection(connCtx, settings, nil)
	return result, public(err)
}

// Connection checks and background analysis share the same execution slot.
func (s *Service) claimRuntime() (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, model.NewError(model.Canceled, "Mornstack is closing.")
	}
	select {
	case s.slot <- struct{}{}:
		s.worker.Add(1)
		return func() {
			<-s.slot
			s.worker.Done()
		}, nil
	default:
		return nil, model.NewError(model.Conflict, "Wait for the active analysis or connection check to finish.")
	}
}

func (s *Service) linkedContext(ctx context.Context, timeout time.Duration) (context.Context, func()) {
	connCtx, cancel := context.WithTimeout(ctx, timeout)
	stop := context.AfterFunc(s.ctx, cancel)
	return connCtx, func() {
		stop()
		cancel()
	}
}

// Foreground task Q&A may wait for a running planner; diagnostics never queue.
func (s *Service) waitRuntime(ctx context.Context) (func(), error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, model.NewError(model.Canceled, "Mornstack is closing.")
	}
	s.worker.Add(1)
	s.mu.Unlock()
	select {
	case s.slot <- struct{}{}:
		return func() {
			<-s.slot
			s.worker.Done()
		}, nil
	case <-ctx.Done():
		s.worker.Done()
		return nil, model.NewError(model.TimedOut, "Codex is busy. Try again shortly.")
	}
}

func validateDraftKey(input model.SettingsInput) error {
	if input.RemoveAPIKey && (!input.ConnectionMode.UsesProviderEndpoint() || input.APIKey != "") {
		return model.NewError(model.InvalidInput, "移除密钥时请不要填写新密钥。")
	}
	if input.APIKey != "" && (!input.ConnectionMode.UsesProviderEndpoint() || len(input.APIKey) > 8192 || strings.ContainsAny(input.APIKey, "\x00\r\n")) {
		return model.NewError(model.InvalidInput, "API Key 格式无效。")
	}
	return nil
}

func (s *Service) CheckConnection(ctx context.Context, id string, input model.SettingsInput) (model.Runtime, error) {
	if id == "" {
		return model.Runtime{}, model.NewError(model.InvalidInput, "缺少检测标识。")
	}
	next := input.Settings
	if err := planner.NormalizeConnection(&next); err != nil {
		return model.Runtime{}, err
	}
	if err := validateDraftKey(input); err != nil {
		return model.Runtime{}, err
	}
	release, err := s.claimRuntime()
	if err != nil {
		return model.Runtime{}, err
	}
	defer release()
	checkCtx, cancel := s.linkedContext(ctx, 30*time.Second)
	s.mu.Lock()
	s.checkID, s.checkCancel = id, cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.checkID, s.checkCancel = "", nil
		s.mu.Unlock()
	}()
	previous, err := s.GetSettings()
	if err != nil {
		return model.Runtime{}, err
	}
	next.HasAPIKey = !input.RemoveAPIKey && next.BaseURL == previous.BaseURL && previous.HasAPIKey
	checker, ok := s.planner.(interface {
		CheckConnection(context.Context, model.Settings, string) (model.Runtime, error)
	})
	if !ok {
		return model.Runtime{}, model.NewError(model.RunFailed, "当前执行器无法检测连接。")
	}
	rt, err := checker.CheckConnection(checkCtx, next, input.APIKey)
	return rt, public(err)
}
func (s *Service) CancelConnectionCheck(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == s.checkID && s.checkCancel != nil {
		s.checkCancel()
	}
}
