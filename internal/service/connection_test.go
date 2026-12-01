package service

import (
	"context"
	"github.com/7innng/mornstack/internal/model"
	"testing"
	"time"
)

type diagnosticPlanner struct {
	fakeEngine
	started chan model.Settings
}

func (p diagnosticPlanner) CheckConnection(ctx context.Context, s model.Settings, key string) (model.Runtime, error) {
	p.started <- s
	<-ctx.Done()
	return model.Runtime{}, model.NewError(model.Canceled, "canceled")
}
func TestDraftCheckIsCancelableAndLeavesSettingsAlone(t *testing.T) {
	engine := diagnosticPlanner{started: make(chan model.Settings, 1)}
	s, _ := inboxService(t, engine, time.Now)
	cfg, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	draft := cfg
	draft.ConnectionMode = model.Custom
	draft.Model = "vendor/model"
	draft.BaseURL = "https://provider.example/v1"
	draft.HasAPIKey = true
	done := make(chan error, 1)
	// Start after the initial short-lived queue inspection yields its slot.
	go func() {
		for {
			_, err := s.CheckConnection(t.Context(), "one", model.SettingsInput{Settings: draft, APIKey: "synthetic"})
			if err == nil || model.PublicError(err).Code != model.Conflict {
				done <- err
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	select {
	case checked := <-engine.started:
		if checked.HasAPIKey {
			t.Fatal("trusted draft key flag")
		}
	case <-time.After(time.Second):
		t.Fatal("probe did not start")
	}
	if current, err := s.GetSettings(); err != nil || current != cfg {
		t.Fatal("probe changed or blocked settings")
	}
	if _, err := s.CheckConnection(t.Context(), "two", model.SettingsInput{Settings: draft}); model.PublicError(err).Code != model.Conflict {
		t.Fatalf("expected busy: %v", err)
	}
	s.CancelConnectionCheck("one")
	select {
	case err := <-done:
		if model.PublicError(err).Code != model.Canceled {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("probe was not canceled")
	}
	draft.ConsentGranted = true
	if _, err := s.UpdateSettings(model.SettingsInput{Settings: draft, ConfirmDataTransfer: true}); err != nil {
		t.Fatal(err)
	}
	draft.BaseURL = "https://different.example/v1"
	if _, err := s.UpdateSettings(model.SettingsInput{Settings: draft}); model.PublicError(err).Code != model.ConsentRequired {
		t.Fatal("old consent accepted for a different endpoint")
	}
}

func TestAPIConnectionRequiresConsentAndSavesItsEndpoint(t *testing.T) {
	s, _ := inboxService(t, fakeEngine{}, time.Now)
	cfg, err := s.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnectionMode = model.API
	cfg.BaseURL = "https://service.example/v1"
	cfg.Model = "vendor/vision"
	cfg.ConsentGranted = true
	if _, err := s.UpdateSettings(model.SettingsInput{Settings: cfg}); model.PublicError(err).Code != model.ConsentRequired {
		t.Fatalf("API mode transferred without consent: %v", err)
	}
	if _, err := s.UpdateSettings(model.SettingsInput{Settings: cfg, ConfirmDataTransfer: true}); err != nil {
		t.Fatal(err)
	}
	saved, err := s.GetSettings()
	if err != nil || saved.ConnectionMode != model.API || saved.BaseURL != cfg.BaseURL || saved.Model != cfg.Model {
		t.Fatalf("wrong saved API connection: %+v %v", saved, err)
	}
}
