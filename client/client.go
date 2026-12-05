// Package client 是 WhoToken 验真服务的公开 Go 客户端。
// 宿主只通过本包与独立服务协作，不引用本仓 internal 实现。
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client 验真服务客户端。
// Token 为历史兼容字段：当前 WhoToken 是内部工具，不启用自身鉴权，该字段不再发送。
type Client struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

// Identity 归一后的门户身份（与 HTTP 契约一致）。
type Identity struct {
	Valid     bool     `json:"valid"`
	Username  string   `json:"username,omitempty"`
	Realname  string   `json:"realname,omitempty"`
	OrgCode   string   `json:"org_code,omitempty"`
	OrgName   string   `json:"org_name,omitempty"`
	DepartIDs string   `json:"depart_ids,omitempty"`
	Roles     []string `json:"roles,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

// PortalView 已启用门户的接线摘要，不含凭据。
type PortalView struct {
	Name           string `json:"name"`
	DisplayName    string `json:"display_name"`
	Category       string `json:"category"`
	Kind           string `json:"kind"`
	Source         string `json:"source"`
	Enabled        bool   `json:"enabled"`
	BaseURL        string `json:"base_url"`
	IntrospectPath string `json:"introspect_path"`
	ThirdType      string `json:"third_type"`
	TenantID       string `json:"tenant_id"`
	TimeoutMS      int    `json:"timeout_ms"`
	ExtraJSON      string `json:"extra_json"`
}

type envelope struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) (json.RawMessage, error) {
	url := strings.TrimRight(c.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("验真服务不可达: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("响应非预期格式（HTTP %d）: %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK {
		code := strings.Trim(string(env.Code), `"`)
		if code == "" {
			code = fmt.Sprintf("HTTP_%d", resp.StatusCode)
		}
		return nil, fmt.Errorf("%s: %s", code, env.Message)
	}
	return env.Data, nil
}

// Introspect 把门户令牌交给验真服务，返回归一身份。
// valid=false 是门户给出的结论，不是 error。
func (c *Client) Introspect(ctx context.Context, portal, token string) (Identity, error) {
	payload, err := json.Marshal(map[string]string{"portal": portal, "token": token})
	if err != nil {
		return Identity{}, err
	}
	data, err := c.do(ctx, http.MethodPost, "/v1/introspect", strings.NewReader(string(payload)))
	if err != nil {
		return Identity{}, err
	}
	var identity Identity
	if err := json.Unmarshal(data, &identity); err != nil {
		return Identity{}, fmt.Errorf("身份响应解析失败: %w", err)
	}
	return identity, nil
}

// ListPortals 返回已启用门户的接线摘要，供调试页展示。
func (c *Client) ListPortals(ctx context.Context) ([]PortalView, error) {
	data, err := c.do(ctx, http.MethodGet, "/v1/portals", nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Portals []PortalView `json:"portals"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("门户清单解析失败: %w", err)
	}
	return result.Portals, nil
}
