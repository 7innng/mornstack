package planner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/7innng/mornstack/internal/model"
)

func TestDetectMagpieListsOnlyExplicitGPTModels(t *testing.T) {
	keyForwarded := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/hello":
			w.Write([]byte(`{"name":"magpie","version":"test"}`))
		case "/v1/models":
			keyForwarded <- r.Header.Get("Authorization") == "Bearer fixture-key"
			w.Write([]byte(`{"data":[{"id":"codex/gpt-b"},{"id":"gpt-a"},{"id":"gpt-a"},{"id":"group/gpt-a"},{"id":"other/gpt-a"},{"id":"openai/codex/gpt-a"},{"id":"claude-a"}]}`))
		default:
			t.Error("unexpected request:", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	result, err := detectMagpie(t.Context(), server.URL, "fixture-key")
	if err != nil || result.BaseURL != server.URL+"/v1" || !slices.Equal(result.Models, []string{"codex/gpt-b", "gpt-a"}) {
		t.Fatalf("wrong gateway result: %+v %v", result, err)
	}
	if !<-keyForwarded {
		t.Fatal("gateway key missing")
	}
	selected := route{id: "mornstack_magpie", baseURL: server.URL + "/v1", model: "gpt-a", key: "fixture-key"}
	args := strings.Join(selected.args(), " ")
	if strings.Contains(args, "fixture-key") || !strings.Contains(args, ".env_key=") {
		t.Fatal("gateway key must only enter the environment")
	}
}

func TestSharedCodexHomeCannotBeSelected(t *testing.T) {
	shared := filepath.Join(t.TempDir(), "shared")
	t.Setenv("CODEX_HOME", shared)
	_, err := New(Options{CodexHome: shared})
	if model.PublicError(err).Code != model.InvalidInput {
		t.Fatalf("expected shared home to be rejected: %v", err)
	}
}

func TestUnsupportedCLIRejected(t *testing.T) {
	engine, err := New(Options{CodexHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.DetectCodex(context.Background(), "/usr/bin/true"); model.PublicError(err).Code != model.SandboxUnsupported {
		t.Fatalf("expected sandbox_unsupported: %v", err)
	}
}
