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
		method TEXT NOT NULL DEFAULT 'GET',
		path TEXT NOT NULL DEFAULT '',
		headers_json TEXT NOT NULL DEFAULT '{}',
		body_template TEXT NOT NULL DEFAULT '',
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

	apiColumns = `id, portal_name, name, display_name, purpose, method, path,
		headers_json, body_template, description, enabled, sort_order, updated_at`
)

var (
	// ErrAPINotFound 表示所选实例下没有这条接口。
	ErrAPINotFound = errors.New("接口不存在")
	apiNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	allowedMethods = map[string]bool{
		http.MethodGet: true, http.MethodPost: true, http.MethodPut: true,
		http.MethodPatch: true, http.MethodDelete: true, http.MethodHead: true,
	}
	// 不跟随重定向，避免带令牌的请求被转到别的地址。
	apiHTTPClient = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

// PortalAPI 是一个门户实例下的外部接口登记（验真、身份、组织等）。
type PortalAPI struct {
	ID           int64  `json:"id"`
	PortalName   string `json:"portal_name"`
	Name         string `json:"name"`
	DisplayName  string `json:"display_name"`
	Purpose      string `json:"purpose"`
	Method       string `json:"method"`
	Path         string `json:"path"`
	HeadersJSON  string `json:"headers_json"`
	BodyTemplate string `json:"body_template"`
	Description  string `json:"description"`
	Enabled      bool   `json:"enabled"`
	SortOrder    int    `json:"sort_order"`
	UpdatedAt    string `json:"updated_at"`
}

// APIInput 是页面新增/编辑接口时提交的字段。
type APIInput struct {
	Name         string `json:"name"`
	DisplayName  string `json:"display_name"`
	Purpose      string `json:"purpose"`
	Method       string `json:"method"`
	Path         string `json:"path"`
	HeadersJSON  string `json:"headers_json"`
	BodyTemplate string `json:"body_template"`
	Description  string `json:"description"`
	Enabled      bool   `json:"enabled"`
	SortOrder    int    `json:"sort_order"`
}

// DebugResult 是一次接口调试调用的原始结果。令牌只在打码后的预览里出现。
type DebugResult struct {
	Status         int    `json:"status"`
	ElapsedMS      int64  `json:"elapsed_ms"`
	RequestPreview string `json:"request_preview"`
	Body           string `json:"body"`
	Truncated      bool   `json:"truncated"`
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAPI(row rowScanner) (PortalAPI, error) {
	var a PortalAPI
	var enabled int
	if err := row.Scan(
		&a.ID, &a.PortalName, &a.Name, &a.DisplayName, &a.Purpose, &a.Method, &a.Path,
		&a.HeadersJSON, &a.BodyTemplate, &a.Description, &enabled, &a.SortOrder, &a.UpdatedAt,
	); err != nil {
		return PortalAPI{}, err
	}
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
		(portal_name, name, display_name, purpose, method, path, headers_json, body_template, description, enabled, sort_order, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 0, ?)`,
		p.Name, "introspect", "令牌验真", "验真", http.MethodGet, path, headers, "",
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
		(portal_name, name, display_name, purpose, method, path, headers_json, body_template, description, enabled, sort_order, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.PortalName, a.Name, a.DisplayName, a.Purpose, a.Method, a.Path, a.HeadersJSON,
		a.BodyTemplate, a.Description, boolToInt(a.Enabled), a.SortOrder, a.UpdatedAt)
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
		name = ?, display_name = ?, purpose = ?, method = ?, path = ?, headers_json = ?, body_template = ?,
		description = ?, enabled = ?, sort_order = ?, updated_at = ?
		WHERE portal_name = ? AND name = ?`,
		a.Name, a.DisplayName, a.Purpose, a.Method, a.Path, a.HeadersJSON, a.BodyTemplate,
		a.Description, boolToInt(a.Enabled), a.SortOrder, a.UpdatedAt, portalName, apiName)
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
	headers, err := normalizeHeadersJSON(input.HeadersJSON)
	if err != nil {
		return PortalAPI{}, err
	}
	purpose := strings.TrimSpace(input.Purpose)
	if purpose == "" {
		purpose = "自定义"
	}
	return PortalAPI{
		PortalName:   strings.TrimSpace(portalName),
		Name:         name,
		DisplayName:  strings.TrimSpace(input.DisplayName),
		Purpose:      purpose,
		Method:       method,
		Path:         path,
		HeadersJSON:  headers,
		BodyTemplate: input.BodyTemplate,
		Description:  strings.TrimSpace(input.Description),
		Enabled:      input.Enabled,
		SortOrder:    input.SortOrder,
		UpdatedAt:    nowString(),
	}, nil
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
	method, endpoint, headers, body, err := buildAPIRequest(p, a, token, false)
	if err != nil {
		return DebugResult{}, err
	}
	_, previewEndpoint, previewHeaders, previewBody, err := buildAPIRequest(p, a, token, true)
	if err != nil {
		return DebugResult{}, err
	}
	preview := requestPreview(method, previewEndpoint, previewHeaders, previewBody)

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
		return DebugResult{}, fmt.Errorf("构造接口请求失败")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	start := time.Now()
	resp, err := apiHTTPClient.Do(req)
	if err != nil {
		return DebugResult{}, fmt.Errorf("接口不可达: %s", sanitizeUpstreamError(err, token))
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDebugBody+1))
	if err != nil {
		return DebugResult{}, fmt.Errorf("读取接口响应失败")
	}
	truncated := len(raw) > maxDebugBody
	if truncated {
		raw = raw[:maxDebugBody]
	}
	return DebugResult{
		Status:         resp.StatusCode,
		ElapsedMS:      time.Since(start).Milliseconds(),
		RequestPreview: preview,
		Body:           string(raw),
		Truncated:      truncated,
	}, nil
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
	endpoint := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/") + "/" + strings.TrimLeft(path, "/")
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", "", nil, "", fmt.Errorf("实例服务地址不合法")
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
