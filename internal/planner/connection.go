package planner

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

var providerModel = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./:@+-]{0,199}$`)

// NormalizeConnection validates both saved settings and unsaved connection tests.
func NormalizeConnection(s *model.Settings) error {
	s.Model = strings.TrimSpace(s.Model)
	s.CodexPath = strings.TrimSpace(s.CodexPath)
	if s.ConnectionMode != model.API && s.CodexPath != "" && !filepath.IsAbs(s.CodexPath) {
		return model.NewError(model.InvalidInput, "Codex 路径必须为绝对路径。")
	}
	if s.ProxyMode == "" {
		s.ProxyMode = "auto"
	}
	s.ProxyURL = strings.TrimSpace(s.ProxyURL)
	if s.ProxyMode != "manual" && s.ProxyMode != "auto" && s.ProxyMode != "off" {
		return model.NewError(model.InvalidInput, "请选择代理方式。")
	}
	if s.ProxyMode == "manual" || s.ProxyURL != "" {
		u, err := url.Parse(s.ProxyURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
			return model.NewError(model.InvalidInput, "请输入不含凭据的代理地址和端口。")
		}
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" && u.Scheme != "socks5h") {
			return model.NewError(model.InvalidInput, "代理需使用 HTTP、HTTPS 或 SOCKS5，并指定端口。")
		}
	}
	switch s.ConnectionMode {
	case model.Direct:
		if s.Model != "" && !GPTModel(s.Model, false) {
			return model.NewError(model.ModelUnavailable, "请选择直连支持的 GPT 模型。")
		}
	case model.Magpie:
		if !GPTModel(s.Model, true) {
			return model.NewError(model.ModelUnavailable, "请选择 Magpie 中的 GPT 模型。")
		}
	case model.Custom, model.API:
		s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
		u, err := url.Parse(s.BaseURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()))) {
			return model.NewError(model.InvalidInput, "Base URL 需使用 HTTPS；本机服务可使用 HTTP。请勿在地址中放密钥。")
		}
		if !providerModel.MatchString(s.Model) {
			return model.NewError(model.ModelUnavailable, "请输入服务商提供的模型 ID。")
		}
		if s.ContextWindow < 0 || s.ContextWindow > 100000000 || (s.ContextWindow > 0 && s.ContextWindow < 1024) {
			return model.NewError(model.InvalidInput, "请填写模型支持的上下文 token 数，或留空使用模型默认值。")
		}
	default:
		return model.NewError(model.InvalidInput, "请选择连接方式。")
	}
	return nil
}

// CheckConnection sends synthetic data, never files from an added project.
func (e *Engine) CheckConnection(ctx context.Context, s model.Settings, key string) (model.Runtime, error) {
	if s.ConnectionMode == model.API {
		return e.checkAPIConnection(ctx, s, key)
	}
	rt, err := e.detectToolFreeCodex(ctx, s.CodexPath)
	if err != nil {
		return model.Runtime{}, err
	}
	selected, err := e.connectionWithKey(ctx, rt, s, key)
	if err != nil {
		return model.Runtime{}, err
	}
	dir, err := os.MkdirTemp("", "mornstack-check-")
	if err != nil {
		return model.Runtime{}, err
	}
	defer os.RemoveAll(dir)
	dir, err = canonicalDir(dir)
	if err != nil {
		return model.Runtime{}, err
	}
	req := structuredRequest{project: dir, prompt: "Return ok=true.", schema: `{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"],"additionalProperties":false}`, noTools: true, limit: 1024}
	data, _, err := e.runStructured(ctx, rt.Path, e.userHome, e.home, req, selected, nil)
	if err != nil {
		return model.Runtime{}, err
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if json.Unmarshal(data, &result) != nil || !result.OK {
		return model.Runtime{}, model.NewError(model.InvalidPlan, "模型未返回预期的结构化结果。")
	}
	return rt, nil
}

func (e *Engine) checkAPIConnection(ctx context.Context, settings model.Settings, draftKey string) (model.Runtime, error) {
	selected, err := e.connectionWithKey(ctx, model.Runtime{}, settings, draftKey)
	if err != nil {
		return model.Runtime{}, err
	}
	fixture, cleanup, err := newFixture()
	if err != nil {
		return model.Runtime{}, err
	}
	defer cleanup()
	data, _, err := runProjectAPI(ctx, structuredRequest{
		project: fixture.project,
		prompt:  "Use read_file to read line 1 of panel.txt, and return its exact text as value.",
		schema:  `{"type":"object","properties":{"value":{"type":"string"}},"required":["value"],"additionalProperties":false}`,
		limit:   1024, requireProjectRead: true,
	}, selected, nil)
	if err != nil {
		return model.Runtime{}, err
	}
	var proof struct {
		Value string `json:"value"`
	}
	if decodeStructured(data, &proof) != nil || proof.Value != "mornstack-probe-project" {
		return model.Runtime{}, model.NewError(model.InvalidPlan, "模型没有正确完成读取和结构化输出测试。")
	}
	return apiRuntime(), nil
}
