package portal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	apiTableSQL = `CREATE TABLE IF NOT EXISTS portal_apis (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		portal_name TEXT NOT NULL,
		name TEXT NOT NULL,
		display_name TEXT NOT NULL DEFAULT '',
		purpose TEXT NOT NULL DEFAULT '',
		targets TEXT NOT NULL DEFAULT '[]',
		method TEXT NOT NULL DEFAULT 'GET',
		path TEXT NOT NULL DEFAULT '',
		reference_path TEXT NOT NULL DEFAULT '',
		base_url TEXT NOT NULL DEFAULT '',
		headers_json TEXT NOT NULL DEFAULT '{}',
		body_template TEXT NOT NULL DEFAULT '',
		request_script TEXT NOT NULL DEFAULT '',
		response_script TEXT NOT NULL DEFAULT '',
		description TEXT NOT NULL DEFAULT '',
		enabled INTEGER NOT NULL DEFAULT 1,
		sort_order INTEGER NOT NULL DEFAULT 0,
		updated_at TEXT NOT NULL,
		UNIQUE(portal_name, name)
	)`
	metaTableSQL = `CREATE TABLE IF NOT EXISTS meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL DEFAULT ''
	)`
	apiIndexSQL  = `CREATE INDEX IF NOT EXISTS idx_portal_apis ON portal_apis(portal_name, sort_order, id)`
	maxDebugBody = 64 << 10
	// maxScriptBytes 与 scripts.MaxSourceBytes 一致，存储层先挡住超大源码。
	maxScriptBytes = 32 << 10

	apiColumns = `id, portal_name, name, display_name, purpose, targets, method, path,
		reference_path, base_url, headers_json, body_template, request_script, response_script,
		description, enabled, sort_order, updated_at`
)

// RequestIDHeader / GTabTraceIDHeader 是 C 与宿主、上游共用的两层链路 ID：
// 前者一次 HTTP 请求一个，后者一次分享会话一个；入站接收、出站透传同一对值。
const (
	RequestIDHeader   = "X-Request-Id"
	GTabTraceIDHeader = "X-Gtab-Trace-Id"
)

type requestIDContextKey struct{}
type gtabTraceIDContextKey struct{}

// WithRequestID 把本次入站请求的链路 ID 放进上下文，供出站调用透传。
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, id)
}

// RequestIDFromContext 读取链路 ID；没有中间件时返回空串。
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}

// WithGTabTraceID 把本次入站请求的会话级链路 ID 放进上下文，供出站调用透传。
func WithGTabTraceID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, gtabTraceIDContextKey{}, id)
}

// GTabTraceIDFromContext 读取会话级链路 ID；入站未带该头时返回空串。
func GTabTraceIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(gtabTraceIDContextKey{}).(string)
	return id
}

// TraceHeaders 汇总本次入站需要透传给上游的链路 ID 头；两个 ID 都缺失时返回空 map。
// 这里只放 ID，不含任何会话凭据，也不含门户令牌。
func TraceHeaders(ctx context.Context) map[string]string {
	headers := make(map[string]string, 2)
	if id := RequestIDFromContext(ctx); id != "" {
		headers[RequestIDHeader] = id
	}
	if id := GTabTraceIDFromContext(ctx); id != "" {
		headers[GTabTraceIDHeader] = id
	}
	return headers
}

var (
	// ErrAPINotFound 表示所选实例下没有这条接口。
	ErrAPINotFound           = errors.New("接口不存在")
	apiNamePattern           = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	targetPattern            = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	reservedTargets          = map[string]bool{"portal": true, "identity": true, "apis": true}
	defaultIntrospectTargets = []string{"valid", "username", "realname", "org_code", "org_name", "depart_ids", "roles"}
	allowedMethods           = map[string]bool{
		http.MethodGet: true, http.MethodPost: true, http.MethodPut: true,
		http.MethodPatch: true, http.MethodDelete: true, http.MethodHead: true,
	}
	// 不跟随重定向，避免带令牌的请求被转到别的地址。
	apiHTTPClient = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

// PortalAPI 是一个门户实例下的外部接口登记。
// ReferencePath 是模板给出的「对标接口」（功能点基线，不随现场改名而变）；
// BaseURL + Path 是「实际接口」：BaseURL 为空时跟随实例的 base_url。
type PortalAPI struct {
	ID             int64    `json:"id"`
	PortalName     string   `json:"portal_name"`
	Name           string   `json:"name"`
	DisplayName    string   `json:"display_name"`
	Purpose        string   `json:"purpose"`
	Targets        []string `json:"targets"`
	Method         string   `json:"method"`
	Path           string   `json:"path"`
	ReferencePath  string   `json:"reference_path"`
	BaseURL        string   `json:"base_url"`
	HeadersJSON    string   `json:"headers_json"`
	BodyTemplate   string   `json:"body_template"`
	RequestScript  string   `json:"request_script"`
	ResponseScript string   `json:"response_script"`
	Description    string   `json:"description"`
	Enabled        bool     `json:"enabled"`
	SortOrder      int      `json:"sort_order"`
	UpdatedAt      string   `json:"updated_at"`
}

// APIInput 是页面新增/编辑接口时提交的字段。
type APIInput struct {
	Name           string   `json:"name"`
	DisplayName    string   `json:"display_name"`
	Purpose        string   `json:"purpose"`
	Targets        []string `json:"targets"`
	Method         string   `json:"method"`
	Path           string   `json:"path"`
	ReferencePath  string   `json:"reference_path"`
	BaseURL        string   `json:"base_url"`
	HeadersJSON    string   `json:"headers_json"`
	BodyTemplate   string   `json:"body_template"`
	RequestScript  string   `json:"request_script"`
	ResponseScript string   `json:"response_script"`
	Description    string   `json:"description"`
	Enabled        bool     `json:"enabled"`
	SortOrder      int      `json:"sort_order"`
}

// DebugResult 是一次接口调试调用的原始结果。
// 所有面向调用方的信息都经过令牌打码；真实令牌只用于服务端发出的那一次 HTTP 请求。
type DebugResult struct {
	Status          int               `json:"status"`
	ElapsedMS       int64             `json:"elapsed_ms"`
	RequestMethod   string            `json:"request_method"`
	RequestURL      string            `json:"request_url"`
	RequestHeaders  map[string]string `json:"request_headers"`
	RequestBody     string            `json:"request_body"`
	ResponseHeaders map[string]string `json:"response_headers"`
	RequestPreview  string            `json:"request_preview"`
	Body            string            `json:"body"`
	Truncated       bool              `json:"truncated"`
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAPI(row rowScanner) (PortalAPI, error) {
	var a PortalAPI
	var enabled int
	var targetsJSON string
	if err := row.Scan(
		&a.ID, &a.PortalName, &a.Name, &a.DisplayName, &a.Purpose, &targetsJSON, &a.Method, &a.Path,
		&a.ReferencePath, &a.BaseURL, &a.HeadersJSON, &a.BodyTemplate, &a.RequestScript, &a.ResponseScript,
		&a.Description, &enabled, &a.SortOrder, &a.UpdatedAt,
	); err != nil {
		return PortalAPI{}, err
	}
	targets, err := decodeTargets(targetsJSON)
	if err != nil {
		return PortalAPI{}, err
	}
	a.Targets = targets
	a.Enabled = enabled != 0
	return a, nil
}

// EnsureStarterAPI 在首次查看某实例时写入一条由验真配置派生的起始接口。
// 写入标记落在 meta 表，用户删光接口后不会自动重建。
func EnsureStarterAPI(p Portal) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	key := "starter_api:" + p.Name
	var value string
	err = db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取接口初始化标记失败: %w", err)
	}

	path := strings.TrimSpace(p.IntrospectPath)
	if path == "" {
		path = "/getInfo"
	}
	headers := "{}"
	if p.Kind == KindRuoYi {
		headers = `{"Authorization":"Bearer {token}"}`
	}
	_, err = db.Exec(`INSERT OR IGNORE INTO portal_apis
		(portal_name, name, display_name, purpose, targets, method, path, reference_path, base_url,
		 headers_json, body_template, request_script, response_script, description, enabled, sort_order, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, 1, 0, ?)`,
		p.Name, "introspect", "令牌验真", "验真", encodeTargets(defaultIntrospectTargets),
		http.MethodGet, path, path, headers, "", defaultRequestScript, starterResponseScript(p.Kind),
		"由实例验真配置生成，可按需修改。", nowString())
	if err != nil {
		return fmt.Errorf("初始化接口失败: %w", err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, key, nowString()); err != nil {
		return fmt.Errorf("写入接口初始化标记失败: %w", err)
	}
	return nil
}

// ListAPIs 返回实例下的接口清单，按排序值与 id 稳定排列。
func ListAPIs(portalName string) ([]PortalAPI, error) {
	db, err := openDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	rows, err := db.Query(`SELECT `+apiColumns+` FROM portal_apis WHERE portal_name = ? ORDER BY sort_order, id`, portalName)
	if err != nil {
		return nil, fmt.Errorf("读取接口清单失败: %w", err)
	}
	defer rows.Close()

	out := make([]PortalAPI, 0)
	for rows.Next() {
		a, err := scanAPI(rows)
		if err != nil {
			return nil, fmt.Errorf("读取接口清单失败: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取接口清单失败: %w", err)
	}
	return out, nil
}

// GetAPI 按接口标识读取一条接口。
func GetAPI(portalName, apiName string) (PortalAPI, error) {
	db, err := openDB()
	if err != nil {
		return PortalAPI{}, err
	}
	defer db.Close()

	a, err := scanAPI(db.QueryRow(`SELECT `+apiColumns+` FROM portal_apis WHERE portal_name = ? AND name = ?`, portalName, apiName))
	if errors.Is(err, sql.ErrNoRows) {
		return PortalAPI{}, ErrAPINotFound
	}
	if err != nil {
		return PortalAPI{}, fmt.Errorf("读取接口失败: %w", err)
	}
	return a, nil
}

// CreateAPI 新增一条接口。
func CreateAPI(portalName string, input APIInput) (PortalAPI, error) {
	a, err := apiFromInput(portalName, input, "")
	if err != nil {
		return PortalAPI{}, err
	}
	db, err := openDB()
	if err != nil {
		return PortalAPI{}, err
	}
	defer db.Close()

	result, err := db.Exec(`INSERT INTO portal_apis
		(portal_name, name, display_name, purpose, targets, method, path, reference_path, base_url,
		 headers_json, body_template, request_script, response_script, description, enabled, sort_order, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.PortalName, a.Name, a.DisplayName, a.Purpose, encodeTargets(a.Targets), a.Method, a.Path,
		a.ReferencePath, a.BaseURL, a.HeadersJSON, a.BodyTemplate, a.RequestScript, a.ResponseScript,
		a.Description, boolToInt(a.Enabled), a.SortOrder, a.UpdatedAt)
	if err != nil {
		return PortalAPI{}, fmt.Errorf("新增接口失败（接口标识可能重复）: %w", err)
	}
	a.ID, err = result.LastInsertId()
	if err != nil {
		return PortalAPI{}, fmt.Errorf("新增接口失败: %w", err)
	}
	return a, nil
}

// UpdateAPI 修改一条接口，允许通过请求体 name 改名。
func UpdateAPI(portalName, apiName string, input APIInput) (PortalAPI, error) {
	if strings.TrimSpace(input.Name) == "" {
		input.Name = apiName // 兼容不提交 name 的旧客户端：保持原标识
	}
	a, err := apiFromInput(portalName, input, "")
	if err != nil {
		return PortalAPI{}, err
	}
	db, err := openDB()
	if err != nil {
		return PortalAPI{}, err
	}
	defer db.Close()

	if a.Name != apiName {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM portal_apis WHERE portal_name = ? AND name = ?`, portalName, a.Name).Scan(&count); err != nil {
			return PortalAPI{}, fmt.Errorf("检查接口标识失败: %w", err)
		}
		if count > 0 {
			return PortalAPI{}, fmt.Errorf("接口标识 %q 已存在", a.Name)
		}
	}

	result, err := db.Exec(`UPDATE portal_apis SET
		name = ?, display_name = ?, purpose = ?, targets = ?, method = ?, path = ?,
		reference_path = ?, base_url = ?, headers_json = ?, body_template = ?,
		request_script = ?, response_script = ?, description = ?, enabled = ?, sort_order = ?, updated_at = ?
		WHERE portal_name = ? AND name = ?`,
		a.Name, a.DisplayName, a.Purpose, encodeTargets(a.Targets), a.Method, a.Path,
		a.ReferencePath, a.BaseURL, a.HeadersJSON, a.BodyTemplate,
		a.RequestScript, a.ResponseScript, a.Description, boolToInt(a.Enabled), a.SortOrder, a.UpdatedAt,
		portalName, apiName)
	if err != nil {
		return PortalAPI{}, fmt.Errorf("更新接口失败: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return PortalAPI{}, fmt.Errorf("更新接口失败: %w", err)
	}
	if affected == 0 {
		return PortalAPI{}, ErrAPINotFound
	}
	existing, err := GetAPI(portalName, a.Name)
	if err != nil {
		return PortalAPI{}, err
	}
	a.ID = existing.ID
	return a, nil
}

// DeleteAPI 删除一条接口。
func DeleteAPI(portalName, apiName string) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	result, err := db.Exec(`DELETE FROM portal_apis WHERE portal_name = ? AND name = ?`, portalName, apiName)
	if err != nil {
		return fmt.Errorf("删除接口失败: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除接口失败: %w", err)
	}
	if affected == 0 {
		return ErrAPINotFound
	}
	return nil
}

// deleteAPIsForPortal 在删除实例时清理其接口与初始化标记。
func deleteAPIsForPortal(db *sql.DB, portalName string) error {
	if _, err := db.Exec(`DELETE FROM portal_apis WHERE portal_name = ?`, portalName); err != nil {
		return fmt.Errorf("清理实例接口失败: %w", err)
	}
	if _, err := db.Exec(`DELETE FROM meta WHERE key = ?`, "starter_api:"+portalName); err != nil {
		return fmt.Errorf("清理实例接口标记失败: %w", err)
	}
	return nil
}

func apiFromInput(portalName string, input APIInput, fixedName string) (PortalAPI, error) {
	name := strings.TrimSpace(input.Name)
	if fixedName != "" {
		if name != "" && name != fixedName {
			return PortalAPI{}, fmt.Errorf("请求体 name 与路径 name 不一致")
		}
		name = fixedName
	}
	if !apiNamePattern.MatchString(name) {
		return PortalAPI{}, fmt.Errorf("接口标识只能包含字母、数字、点、下划线和连字符，且以字母或数字开头")
	}
	method := strings.ToUpper(strings.TrimSpace(input.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !allowedMethods[method] {
		return PortalAPI{}, fmt.Errorf("不支持的请求方法: %q", method)
	}
	path := strings.TrimSpace(input.Path)
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "://") {
		return PortalAPI{}, fmt.Errorf("接口路径必须是以 / 开头的相对路径")
	}
	// 对标接口是模板的功能点基线；不填时就用当前实际路径当作对标路径。
	referencePath := strings.TrimSpace(input.ReferencePath)
	if referencePath == "" {
		referencePath = path
	}
	if !strings.HasPrefix(referencePath, "/") || strings.Contains(referencePath, "://") {
		return PortalAPI{}, fmt.Errorf("对标接口路径必须是以 / 开头的相对路径")
	}
	// 实际接口 host 可逐条覆盖；留空表示跟随实例 base_url。
	baseURL, err := normalizeAPIBaseURL(input.BaseURL)
	if err != nil {
		return PortalAPI{}, err
	}
	headers, err := normalizeHeadersJSON(input.HeadersJSON)
	if err != nil {
		return PortalAPI{}, err
	}
	if len(input.RequestScript) > maxScriptBytes {
		return PortalAPI{}, fmt.Errorf("请求脚本最多 %d 字节", maxScriptBytes)
	}
	if len(input.ResponseScript) > maxScriptBytes {
		return PortalAPI{}, fmt.Errorf("结果脚本最多 %d 字节", maxScriptBytes)
	}
	purpose := strings.TrimSpace(input.Purpose)
	if purpose == "" {
		purpose = "自定义"
	}
	targets, err := normalizeTargets(input.Targets)
	if err != nil {
		return PortalAPI{}, err
	}
	return PortalAPI{
		PortalName:     strings.TrimSpace(portalName),
		Name:           name,
		DisplayName:    strings.TrimSpace(input.DisplayName),
		Purpose:        purpose,
		Targets:        targets,
		Method:         method,
		Path:           path,
		ReferencePath:  referencePath,
		BaseURL:        baseURL,
		HeadersJSON:    headers,
		BodyTemplate:   input.BodyTemplate,
		RequestScript:  input.RequestScript,
		ResponseScript: input.ResponseScript,
		Description:    strings.TrimSpace(input.Description),
		Enabled:        input.Enabled,
		SortOrder:      input.SortOrder,
		UpdatedAt:      nowString(),
	}, nil
}

func normalizeTargets(values []string) ([]string, error) {
	if len(values) == 0 {
		return []string{}, nil
	}
	if len(values) > 16 {
		return nil, fmt.Errorf("单条接口最多标注 16 个 target")
	}
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, raw := range values {
		target := strings.ToLower(strings.TrimSpace(raw))
		if target == "" {
			continue
		}
		if !targetPattern.MatchString(target) {
			return nil, fmt.Errorf("target %q 只能用小写字母、数字和下划线，且以字母开头", raw)
		}
		if reservedTargets[target] {
			return nil, fmt.Errorf("target %q 是保留字", target)
		}
		if seen[target] {
			continue
		}
		seen[target] = true
		out = append(out, target)
	}
	return out, nil
}

func encodeTargets(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func decodeTargets(value string) ([]string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return []string{}, nil
	}
	var values []string
	if err := json.Unmarshal([]byte(trimmed), &values); err != nil {
		return nil, fmt.Errorf("接口 targets 格式错误: %w", err)
	}
	return normalizeTargets(values)
}

// normalizeAPIBaseURL 校验接口级「实际接口 host」；留空表示跟随实例 base_url。
func normalizeAPIBaseURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("实际接口 host 必须是 http/https 开头且带主机名的地址")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("实际接口 host 不能带凭据、查询串或片段")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func normalizeHeadersJSON(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "{}", nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(value), &parsed); err != nil {
		return "", fmt.Errorf("headers_json 必须是 JSON 对象: %w", err)
	}
	plain := make(map[string]string, len(parsed))
	for key, raw := range parsed {
		text, ok := raw.(string)
		if !ok {
			return "", fmt.Errorf("headers_json 的值必须是字符串: %q", key)
		}
		plain[key] = text
	}
	encoded, err := json.Marshal(plain)
	if err != nil {
		return "", fmt.Errorf("headers_json 格式错误: %w", err)
	}
	return string(encoded), nil
}

// InvokeAPI 用令牌调用选中的外部接口，返回原始响应；请求只在服务端发出。
func InvokeAPI(ctx context.Context, p Portal, a PortalAPI, token string) (DebugResult, error) {
	// 请求信息一律用打码版本；即使上游不可达也一并返回，方便调试台看清目标地址。
	// 两个 header map 先给空对象，保证返回给页面的字段不会是 null。
	result := DebugResult{
		RequestHeaders:  map[string]string{},
		ResponseHeaders: map[string]string{},
	}
	method, endpoint, headers, body, err := buildAPIRequest(p, a, token, false)
	if err != nil {
		return result, err
	}
	_, previewEndpoint, previewHeaders, previewBody, err := buildAPIRequest(p, a, token, true)
	if err != nil {
		return result, err
	}
	traceHeaders := TraceHeaders(ctx)
	for key, value := range traceHeaders {
		// 请求预览必须与实际发出的请求头一致；去掉配置里同名的大小写变体，避免重复。
		for existing := range previewHeaders {
			if strings.EqualFold(existing, key) {
				delete(previewHeaders, existing)
			}
		}
		previewHeaders[key] = value
	}
	result.RequestMethod = method
	result.RequestURL = previewEndpoint
	result.RequestHeaders = previewHeaders
	result.RequestBody = previewBody
	result.RequestPreview = requestPreview(method, previewEndpoint, previewHeaders, previewBody)

	timeout := p.TimeoutMS
	if timeout <= 0 {
		timeout = 5000
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return result, fmt.Errorf("构造接口请求失败")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	for key, value := range traceHeaders {
		req.Header.Set(key, value)
	}

	start := time.Now()
	resp, err := apiHTTPClient.Do(req)
	if err != nil {
		return result, fmt.Errorf("接口不可达: %s", sanitizeUpstreamError(err, token))
	}
	defer resp.Body.Close()
	result.Status = resp.StatusCode
	result.ResponseHeaders = headerSnapshot(resp.Header, token)

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDebugBody+1))
	if err != nil {
		return result, fmt.Errorf("读取接口响应失败")
	}
	truncated := len(raw) > maxDebugBody
	if truncated {
		raw = raw[:maxDebugBody]
	}
	result.ElapsedMS = time.Since(start).Milliseconds()
	result.Body = string(raw)
	result.Truncated = truncated
	return result, nil
}

// headerSnapshot 把响应头收敛成可安全返回的 map，并打码可能回显的令牌。
func headerSnapshot(src http.Header, token string) map[string]string {
	out := make(map[string]string, len(src))
	for key, values := range src {
		joined := strings.Join(values, ", ")
		if token != "" {
			joined = strings.ReplaceAll(joined, token, "<JWT>")
		}
		out[key] = joined
	}
	return out
}

// buildAPIRequest 用 masked=true 生成打码的请求预览，masked=false 生成实际请求。
func buildAPIRequest(p Portal, a PortalAPI, token string, masked bool) (string, string, map[string]string, string, error) {
	pathToken := url.PathEscape(token)
	if masked {
		pathToken = "<JWT>"
	}
	headerToken := token
	if masked {
		headerToken = "<JWT>"
	}
	thirdType := p.ThirdType
	if thirdType == "" {
		thirdType = "dataportal"
	}
	tenantID := p.TenantID
	if tenantID == "" {
		tenantID = "0"
	}

	if strings.Contains(a.Path, "://") || !strings.HasPrefix(strings.TrimSpace(a.Path), "/") {
		return "", "", nil, "", fmt.Errorf("接口路径必须是以 / 开头的相对路径")
	}
	path := strings.NewReplacer(
		"{token}", pathToken,
		"{thirdType}", url.PathEscape(thirdType),
		"{tenantId}", url.PathEscape(tenantID),
	).Replace(strings.TrimSpace(a.Path))
	// 实际接口地址 = 接口级 host 覆盖（若有）或实例 base_url + 实际路径。
	baseURL := strings.TrimSpace(a.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(p.BaseURL)
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", "", nil, "", fmt.Errorf("实际接口地址不合法")
	}

	rawHeaders := make(map[string]string)
	if strings.TrimSpace(a.HeadersJSON) != "" {
		if err := json.Unmarshal([]byte(a.HeadersJSON), &rawHeaders); err != nil {
			return "", "", nil, "", fmt.Errorf("接口请求头格式错误")
		}
	}
	headers := make(map[string]string, len(rawHeaders))
	replacer := strings.NewReplacer(
		"{token}", headerToken,
		"{thirdType}", thirdType,
		"{tenantId}", tenantID,
	)
	for key, value := range rawHeaders {
		headers[key] = replacer.Replace(value)
	}
	body := replacer.Replace(a.BodyTemplate)
	method := strings.ToUpper(strings.TrimSpace(a.Method))
	if !allowedMethods[method] {
		return "", "", nil, "", fmt.Errorf("不支持的请求方法: %q", method)
	}
	return method, endpoint, headers, body, nil
}

func requestPreview(method, endpoint string, headers map[string]string, body string) string {
	var b strings.Builder
	b.WriteString(method)
	b.WriteString(" ")
	b.WriteString(endpoint)
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		b.WriteString("\n" + key + ": " + headers[key])
	}
	if body != "" {
		b.WriteString("\n\n" + body)
	}
	return b.String()
}

func sanitizeUpstreamError(err error, token string) string {
	msg := err.Error()
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "<JWT>")
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}
