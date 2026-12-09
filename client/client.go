// Package client 是 WhoToken 验真服务的公开 Go 客户端。
// 宿主只通过本包与独立服务协作，不引用本仓 internal 实现。
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// 链路 ID 头：单请求 ID 与 go-tab 产品线的会话级 ID 并行透传，互不替代。
const (
	RequestIDHeader   = "X-Request-Id"
	GTabTraceIDHeader = "X-Gtab-Trace-Id"
)

var (
	requestIDValue   = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	gtabTraceIDValue = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
)

type traceContextKey struct{}

type traceIDs struct {
	requestID   string
	gtabTraceID string
}

// WithTrace 把宿主的当前请求 ID 与会话级 gtab 链路 ID 放进 ctx。
// do() 据此注入 B→C 请求头；空值或非法值直接丢弃，C 仍会自己生成单请求 ID。
// X-gtab-token 是会话凭据，不属于链路 ID，不由本函数传给 C。
func WithTrace(ctx context.Context, requestID, gtabTraceID string) context.Context {
	trace := traceIDs{}
	if requestIDValue.MatchString(requestID) {
		trace.requestID = requestID
	}
	if gtabTraceIDValue.MatchString(gtabTraceID) {
		trace.gtabTraceID = gtabTraceID
	}
	return context.WithValue(ctx, traceContextKey{}, trace)
}

// Client 验真服务客户端。
// Token 为历史兼容字段：宿主验真链路不需要自身鉴权，该字段不再发送；调试台登录使用独立 cookie 会话。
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

// FieldMeta 是验真字段的自描述；sql_key 由验真服务决定，宿主不维护字段注册表。
type FieldMeta struct {
	Value         any      `json:"value"`
	Type          string   `json:"type"`
	SQLKey        string   `json:"sql_key,omitempty"`
	LegacySQLKeys []string `json:"legacy_sql_keys,omitempty"`
	SQLEligible   bool     `json:"sql_eligible"`
	Trusted       bool     `json:"trusted"`
	Display       bool     `json:"display,omitempty"`
}

// Verification 是宿主消费的动态字段信封；SchemaVersion 为 0 表示老服务端，走固定字段兼容路径。
type Verification struct {
	SchemaVersion int                  `json:"schema_version"`
	Status        string               `json:"status"`
	ReasonCode    string               `json:"reason_code"`
	Reason        string               `json:"reason"`
	Fields        map[string]FieldMeta `json:"fields"`
}

// AccountHint 是宿主的场景标注：只说明「这次要不要建本地账号」。
// Scene 由宿主自己命名，服务不解释、不据此改变验真行为。
type AccountHint struct {
	Needed bool   `json:"needed,omitempty"`
	Scene  string `json:"scene,omitempty"`
}

// UserTable 是按实例上用户配置的规则生成的用户信息表。
// fields 的字段名由配置决定；status 为 ok 时 fields 才可用。
type UserTable struct {
	Status string         `json:"status"`
	Mode   string         `json:"mode"`
	Fields map[string]any `json:"fields"`
	Reason string         `json:"reason"`
}

// PortalView 已启用门户的接线摘要，不含凭据。
type PortalView struct {
	Name           string   `json:"name"`
	DisplayName    string   `json:"display_name"`
	Category       string   `json:"category"`
	Kind           string   `json:"kind"`
	Source         string   `json:"source"`
	Enabled        bool     `json:"enabled"`
	BaseURL        string   `json:"base_url"`
	IntrospectPath string   `json:"introspect_path"`
	TokenSources   []string `json:"token_sources"`
	ThirdType      string   `json:"third_type"`
	TenantID       string   `json:"tenant_id"`
	TimeoutMS      int      `json:"timeout_ms"`
	ExtraJSON      string   `json:"extra_json"`
	AccountMode    string   `json:"account_mode"`
	AccountRule    string   `json:"account_rule"`
	AccountMapping string   `json:"account_mapping"`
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
	if trace, ok := ctx.Value(traceContextKey{}).(traceIDs); ok {
		if trace.requestID != "" {
			req.Header.Set(RequestIDHeader, trace.requestID)
		}
		if trace.gtabTraceID != "" {
			req.Header.Set(GTabTraceIDHeader, trace.gtabTraceID)
		}
	}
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

// AggregateAPIResult 是按接口顺序执行后单条接口的结果，Output 是结果脚本加工后的内容。
// RequestMethod / RequestURL / RequestHeaders / RequestBody / ResponseHeaders 是打码后的
// 请求与响应快照（令牌为 <JWT>），上游不可达时请求侧字段也会保留，便于宿主定位目标地址。
type AggregateAPIResult struct {
	Name            string            `json:"name"`
	DisplayName     string            `json:"display_name"`
	Targets         []string          `json:"targets"`
	Status          int               `json:"status"`
	ElapsedMS       int64             `json:"elapsed_ms"`
	RequestMethod   string            `json:"request_method"`
	RequestURL      string            `json:"request_url"`
	RequestHeaders  map[string]string `json:"request_headers"`
	RequestBody     string            `json:"request_body"`
	ResponseHeaders map[string]string `json:"response_headers"`
	RequestPreview  string            `json:"request_preview"`
	Body            string            `json:"body"`
	Output          any               `json:"output"`
	Truncated       bool              `json:"truncated"`
	Error           string            `json:"error"`
}

// ForwardedRequest 是宿主复制给 C 的原始请求快照，不是代理转发。
type ForwardedRequest struct {
	Method  string            `json:"method,omitempty"`
	URL     string            `json:"url,omitempty"`
	Path    string            `json:"path,omitempty"`
	Query   map[string]string `json:"query,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Cookies map[string]string `json:"cookies,omitempty"`
}

// AggregateResult 是 B 收到的全部内容：命中实例、约定参数、汇总字段与接口结果列表。
type AggregateResult struct {
	Portal struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Kind        string `json:"kind"`
	} `json:"portal"`
	TokenSource  string               `json:"token_source"`
	StripQuery   []string             `json:"strip_query"`
	Identity     map[string]any       `json:"identity"`
	APIs         []AggregateAPIResult `json:"apis"`
	Verification Verification         `json:"verification"`
	UserTable    UserTable            `json:"user_table"`
}

// Aggregate 提交原始请求快照；服务按 query.portal 直接命中实例，按接口顺序逐条请求并整理结果列表。宿主不解释门户语义。
// 可选的 hint 是场景标注：不传时请求体与旧版完全一致，响应里的 user_table.status 为 skipped。
func (c *Client) Aggregate(ctx context.Context, request ForwardedRequest, hint ...AccountHint) (AggregateResult, error) {
	payload := map[string]any{"request": request}
	if len(hint) > 0 {
		payload["account"] = hint[0]
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return AggregateResult{}, err
	}
	data, err := c.do(ctx, http.MethodPost, "/v1/aggregate", strings.NewReader(string(encoded)))
	if err != nil {
		return AggregateResult{}, err
	}
	var result AggregateResult
	if err := json.Unmarshal(data, &result); err != nil {
		return AggregateResult{}, fmt.Errorf("聚合响应解析失败: %w", err)
	}
	return result, nil
}

// IdentityFromAggregate 把聚合结果的 identity 转成常用身份结构；自定义 target 仍保留在原始 map 里。
func IdentityFromAggregate(result AggregateResult) (Identity, error) {
	raw, err := json.Marshal(result.Identity)
	if err != nil {
		return Identity{}, err
	}
	var identity Identity
	if err := json.Unmarshal(raw, &identity); err != nil {
		return Identity{}, fmt.Errorf("身份字段解析失败: %w", err)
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
