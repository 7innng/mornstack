package planner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAppServerModelListFiltersGPT(t *testing.T) {
	raw := []byte(`{
		"id": 2,
		"result": {
			"data": [
				{"id": "gpt-6.2-sol", "displayName": "GPT-6.2-Sol", "description": "Latest", "isDefault": true, "hidden": false},
				{"id": "gpt-6.2-astra", "displayName": "GPT-6.2-Astra", "hidden": false},
				{"id": "gpt-hidden", "displayName": "Hidden", "hidden": true},
				{"id": "aihub/gpt-6.2-sol", "displayName": "Relay", "hidden": false},
				{"id": "claude-4", "displayName": "Claude", "hidden": false}
			]
		}
	}`)
	models, err := parseAppServerModelList(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 native GPT models, got %d: %+v", len(models), models)
	}
	if models[0].ID != "gpt-6.2-sol" || !models[0].IsDefault {
		t.Fatalf("unexpected first model: %+v", models[0])
	}
	if models[1].ID != "gpt-6.2-astra" {
		t.Fatalf("unexpected second model: %+v", models[1])
	}
}

func TestParseModelsCacheFileSortsByPriority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models_cache.json")
	data := `{
		"models": [
			{"slug": "gpt-5.6-sol", "display_name": "GPT-5.6-Sol", "visibility": "list", "priority": 7},
			{"slug": "gpt-6.1-sol", "display_name": "GPT-6.1-Sol", "visibility": "list", "priority": 1},
			{"slug": "gpt-internal", "display_name": "Hidden", "visibility": "hide", "priority": 0},
			{"slug": "aihub/gpt-6.1-sol", "display_name": "Relay", "visibility": "list", "priority": 2}
		]
	}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	models, err := parseModelsCacheFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].ID != "gpt-6.1-sol" || !models[0].IsDefault || models[1].ID != "gpt-5.6-sol" {
		t.Fatalf("unexpected cached models: %+v", models)
	}
}
