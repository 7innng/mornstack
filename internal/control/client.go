package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/7innng/mornstack/internal/model"
	"github.com/7innng/mornstack/internal/store"
)

type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

func DefaultControlFile() (string, error) {
	if env := strings.TrimSpace(os.Getenv("MORNSTACK_CONTROL_FILE")); env != "" {
		return env, nil
	}
	dir, err := store.DefaultDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ControlFileName), nil
}

func Connect(controlFile string) (*Client, error) {
	if controlFile == "" {
		var err error
		controlFile, err = DefaultControlFile()
		if err != nil {
			return nil, err
		}
	}
	data, err := os.ReadFile(controlFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, model.NewError(model.NotFound, "Mornstack 桌面应用未运行（未找到控制接口文件），请先打开 Mornstack 后重试。")
		}
		return nil, err
	}
	var disc Discovery
	if err := json.Unmarshal(data, &disc); err != nil || disc.URL == "" || disc.Token == "" {
		return nil, model.NewError(model.Internal, "Mornstack 控制接口配置文件损坏，请重启 Mornstack。")
	}
	return &Client{
		baseURL: strings.TrimRight(disc.URL, "/"),
		token:   disc.Token,
		http:    &http.Client{Timeout: 10 * time.Second},
	}, nil
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return model.NewError(model.GatewayUnavailable, "无法连接本地 Mornstack 桌面应用，请确认 Mornstack 正在运行。")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 400 {
		var apiErr model.Error
		if json.Unmarshal(raw, &apiErr) == nil && apiErr.Code != "" {
			return &apiErr
		}
		return model.NewError(model.Internal, fmt.Sprintf("Mornstack 控制接口返回错误 (%d): %s", res.StatusCode, strings.TrimSpace(string(raw))))
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *Client) Projects(ctx context.Context, cwd string) (ProjectsResponse, error) {
	q := url.Values{}
	if cwd != "" {
		q.Set("cwd", cwd)
	}
	var out ProjectsResponse
	err := c.do(ctx, http.MethodGet, "/v1/projects", q, nil, &out)
	return out, err
}

func (c *Client) ListTasks(ctx context.Context, project, cwd, date, status string) (ListTasksResponse, error) {
	q := url.Values{}
	if project != "" {
		q.Set("project", project)
	}
	if cwd != "" {
		q.Set("cwd", cwd)
	}
	if date != "" {
		q.Set("date", date)
	}
	if status != "" {
		q.Set("status", status)
	}
	var out ListTasksResponse
	err := c.do(ctx, http.MethodGet, "/v1/tasks", q, nil, &out)
	return out, err
}

func (c *Client) GetTaskByNumber(ctx context.Context, project, cwd string, number int) (TaskDetailResponse, error) {
	q := url.Values{}
	if project != "" {
		q.Set("project", project)
	}
	if cwd != "" {
		q.Set("cwd", cwd)
	}
	q.Set("number", strconv.Itoa(number))
	var out TaskDetailResponse
	err := c.do(ctx, http.MethodGet, "/v1/tasks/by-number", q, nil, &out)
	return out, err
}

func (c *Client) ListSources(ctx context.Context, project, cwd, date string) (ListSourcesResponse, error) {
	q := url.Values{}
	if project != "" {
		q.Set("project", project)
	}
	if cwd != "" {
		q.Set("cwd", cwd)
	}
	if date != "" {
		q.Set("date", date)
	}
	var out ListSourcesResponse
	err := c.do(ctx, http.MethodGet, "/v1/sources", q, nil, &out)
	return out, err
}

func (c *Client) CompleteTask(ctx context.Context, req CompleteTaskRequest) (CompleteTaskResponse, error) {
	var out CompleteTaskResponse
	err := c.do(ctx, http.MethodPost, "/v1/tasks/complete", nil, req, &out)
	return out, err
}

func (c *Client) SetPRMode(ctx context.Context, req SetPRModeRequest) (model.Project, error) {
	var out struct {
		Project model.Project `json:"project"`
	}
	err := c.do(ctx, http.MethodPost, "/v1/projects/pr-mode", nil, req, &out)
	return out.Project, err
}

func (c *Client) CaptureTodo(ctx context.Context, req CaptureTodoRequest) (model.TodoItem, error) {
	var out struct {
		Todo model.TodoItem `json:"todo"`
	}
	err := c.do(ctx, http.MethodPost, "/v1/todos", nil, req, &out)
	return out.Todo, err
}
