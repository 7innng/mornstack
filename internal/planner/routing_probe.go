package planner

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
)

const routingProbeJSON = `{"decision":"needs_confirmation","projectId":"","confidence":0.3,"reason":"The fixture is ambiguous.","candidates":[]}`

// probeRouting confirms the CLI actually suppresses exploration tools, rather
// than trusting a parsed flag or letting a future version ignore it.
func (e *Engine) probeRouting(ctx context.Context, cli string) error {
	f, cleanup, err := newFixture()
	if err != nil {
		return err
	}
	defer cleanup()
	project := filepath.Join(f.root, "empty")
	if err := os.Mkdir(project, 0700); err != nil {
		return err
	}
	var mu sync.Mutex
	var probeErr error
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		probeErr = checkRoutingProbe(r.Body)
		if probeErr != nil {
			http.Error(w, "capability not available", http.StatusBadRequest)
			return
		}
		item := finalProbeItem()
		item["content"] = []map[string]any{{"type": "output_text", "text": routingProbeJSON, "annotations": []string{}}}
		serveProbeTurn(w, 1, item)
	}))
	defer server.Close()
	route := route{id: "mornstack_routing_probe", model: "gpt-5.4", baseURL: server.URL + "/v1"}
	data, _, err := e.runStructured(ctx, cli, f.root, f.root, structuredRequest{
		project: project, prompt: "Classify a synthetic capture.", images: f.images, schema: RoutingSchema, limit: 4096, noTools: true, reasoningEffort: "low",
	}, route, nil)
	mu.Lock()
	defer mu.Unlock()
	if probeErr != nil {
		return probeErr
	}
	if err != nil {
		return err
	}
	_, err = decodeRoute(data, nil)
	return err
}

func checkRoutingProbe(body io.Reader) error {
	var req probeRequest
	if err := json.NewDecoder(io.LimitReader(body, 6<<20)).Decode(&req); err != nil {
		return err
	}
	for _, tool := range req.Tools {
		if tool.Name != "request_user_input" || tool.Type != "function" {
			return errors.New("routing exposed an exploration tool: " + tool.Name)
		}
	}
	var actual, expected any
	_ = json.Unmarshal([]byte(RoutingSchema), &expected)
	if err := json.Unmarshal(req.Text.Format.Schema, &actual); err != nil || !reflect.DeepEqual(actual, expected) {
		return errors.New("routing schema was not forwarded")
	}
	var images []string
	for _, item := range req.Input {
		for _, part := range item.Content {
			if part.Type == "input_image" && strings.HasPrefix(part.ImageURL, "data:image/") {
				images = append(images, part.ImageURL)
			}
		}
	}
	if len(images) != 2 || images[0] == images[1] {
		return errors.New("routing did not forward both distinct screenshots")
	}
	return nil
}
