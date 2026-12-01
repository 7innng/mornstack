package planner

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/7innng/mornstack/internal/model"
)

func (e *Engine) localCodexHome() string {
	if env := os.Getenv("CODEX_HOME"); filepath.IsAbs(env) {
		if resolved, err := canonicalDir(env); err == nil {
			return resolved
		}
		return filepath.Clean(env)
	}
	shared := filepath.Join(e.userHome, ".codex")
	if resolved, err := canonicalDir(shared); err == nil {
		return resolved
	}
	return shared
}

func (e *Engine) checkLoginInHome(ctx context.Context, cli, codexHome, credStore string) (bool, error) {
	statusCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := process(statusCtx, cli, "login", "-c", `cli_auth_credentials_store="`+credStore+`"`, "status")
	cmd.Dir = e.home
	cmd.Env = commandEnv(e.userHome, codexHome, route{})
	buf := &boundedBuffer{limit: 32 << 10}
	cmd.Stdout, cmd.Stderr = buf, buf
	err := cmd.Run()
	if statusCtx.Err() != nil {
		return false, contextError(statusCtx.Err())
	}
	return err == nil && strings.Contains(buf.String(), "Logged in using ChatGPT"), nil
}

// resolveDirectAuth prefers an existing local ~/.codex sign-in when enabled,
// avoiding a duplicate OAuth flow, and falls back to Mornstack's dedicated home.
func (e *Engine) resolveDirectAuth(ctx context.Context, cli string) (codexHome, credStore, source string, signedIn bool, err error) {
	if e.allowLocalAuth {
		localHome := e.localCodexHome()
		if info, statErr := os.Stat(localHome); statErr == nil && info.IsDir() {
			ok, checkErr := e.checkLoginInHome(ctx, cli, localHome, "auto")
			if checkErr != nil {
				return "", "", "", false, checkErr
			}
			if ok {
				return localHome, "auto", "local_codex", true, nil
			}
		}
	}
	store := defaultCredStore()
	ok, checkErr := e.checkLoginInHome(ctx, cli, e.home, store)
	if checkErr != nil {
		return "", "", "", false, checkErr
	}
	if ok {
		return e.home, store, "mornstack", true, nil
	}
	return e.home, store, "none", false, nil
}

func (e *Engine) CheckAuth(ctx context.Context, settings model.Settings) (model.AuthStatus, error) {
	runtime, err := e.detectToolFreeCodex(ctx, settings.CodexPath)
	if err != nil {
		return model.AuthStatus{}, err
	}
	_, _, source, ok, err := e.resolveDirectAuth(ctx, runtime.Path)
	if err != nil {
		return model.AuthStatus{}, err
	}
	return model.AuthStatus{SignedIn: ok, Source: source}, nil
}

// ListModels fetches the live OpenAI GPT model catalog via `codex app-server`
// (`model/list`), falling back to local Codex `models_cache.json` if offline.
func (e *Engine) ListModels(ctx context.Context, settings model.Settings) ([]model.ModelOption, error) {
	runtime, err := e.detectToolFreeCodex(ctx, settings.CodexPath)
	if err != nil {
		return nil, err
	}
	codexHome, credStore, _, _, err := e.resolveDirectAuth(ctx, runtime.Path)
	if err != nil {
		return nil, err
	}
	if models, liveErr := e.fetchLiveModels(ctx, runtime.Path, codexHome, credStore, selectedProxy(ctx, settings)); liveErr == nil && len(models) > 0 {
		return models, nil
	}
	// Fallback to local Codex cache file if app-server failed or timed out.
	var candidates []string
	if codexHome != "" {
		candidates = append(candidates, filepath.Join(codexHome, "models_cache.json"))
	}
	if e.allowLocalAuth {
		localCache := filepath.Join(e.localCodexHome(), "models_cache.json")
		if !slices.Contains(candidates, localCache) {
			candidates = append(candidates, localCache)
		}
	}
	for _, path := range candidates {
		if models, cacheErr := parseModelsCacheFile(path); cacheErr == nil && len(models) > 0 {
			return models, nil
		}
	}
	return []model.ModelOption{}, nil
}

func (e *Engine) fetchLiveModels(ctx context.Context, cli, codexHome, credStore, proxy string) ([]model.ModelOption, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	cmd := process(rpcCtx, cli, "app-server",
		"-c", `model_provider="openai"`,
		"-c", `cli_auth_credentials_store="`+credStore+`"`,
	)
	cmd.Dir = e.home
	cmd.Env = commandEnv(e.userHome, codexHome, route{proxy: proxy})
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		cancel()
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	writeMsg := func(msg any) error {
		b, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		_, err = stdin.Write(append(b, '\n'))
		return err
	}

	if err := writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"clientInfo": map[string]string{"name": "mornstack", "version": "0.1.0"},
		},
	}); err != nil {
		return nil, err
	}

	reader := bufio.NewReaderSize(stdout, 256<<10)
	readResp := func(wantID int) ([]byte, error) {
		for range 20 {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return nil, err
			}
			var envelope struct {
				ID int `json:"id"`
			}
			if json.Unmarshal(line, &envelope) == nil && envelope.ID == wantID {
				return line, nil
			}
		}
		return nil, io.EOF
	}

	if _, err := readResp(1); err != nil {
		return nil, err
	}
	if err := writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"method":  "initialized",
		"params":  map[string]any{},
	}); err != nil {
		return nil, err
	}
	if err := writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "model/list",
		"params":  map[string]any{},
	}); err != nil {
		return nil, err
	}

	raw, err := readResp(2)
	if err != nil {
		return nil, err
	}
	return parseAppServerModelList(raw)
}

func parseAppServerModelList(raw []byte) ([]model.ModelOption, error) {
	var resp struct {
		Result struct {
			Data []struct {
				ID          string `json:"id"`
				Model       string `json:"model"`
				DisplayName string `json:"displayName"`
				Description string `json:"description"`
				Hidden      bool   `json:"hidden"`
				IsDefault   bool   `json:"isDefault"`
			} `json:"data"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	out := make([]model.ModelOption, 0, len(resp.Result.Data))
	seen := make(map[string]bool)
	for _, entry := range resp.Result.Data {
		if entry.Hidden {
			continue
		}
		id := entry.ID
		if id == "" {
			id = entry.Model
		}
		if !GPTModel(id, false) || seen[id] {
			continue
		}
		seen[id] = true
		name := entry.DisplayName
		if name == "" {
			name = id
		}
		out = append(out, model.ModelOption{
			ID:          id,
			DisplayName: name,
			Description: entry.Description,
			IsDefault:   entry.IsDefault,
		})
	}
	return out, nil
}

func parseModelsCacheFile(path string) ([]model.ModelOption, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cache struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Description string `json:"description"`
			Visibility  string `json:"visibility"`
			Priority    int    `json:"priority"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, err
	}
	type item struct {
		priority int
		opt      model.ModelOption
	}
	items := make([]item, 0, len(cache.Models))
	seen := make(map[string]bool)
	for _, m := range cache.Models {
		if m.Visibility != "" && m.Visibility != "list" {
			continue
		}
		if !GPTModel(m.Slug, false) || seen[m.Slug] {
			continue
		}
		seen[m.Slug] = true
		name := m.DisplayName
		if name == "" {
			name = m.Slug
		}
		items = append(items, item{
			priority: m.Priority,
			opt: model.ModelOption{
				ID:          m.Slug,
				DisplayName: name,
				Description: m.Description,
			},
		})
	}
	slices.SortStableFunc(items, func(a, b item) int {
		return a.priority - b.priority
	})
	out := make([]model.ModelOption, 0, len(items))
	for i, it := range items {
		opt := it.opt
		if i == 0 {
			opt.IsDefault = true
		}
		out = append(out, opt)
	}
	return out, nil
}
