package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-tab/whotoken/backend/internal/portal"
	"github.com/go-tab/whotoken/backend/internal/scripts"
)

// aggregateAPIResult 是顺序执行时一条接口的结果，output 是结果脚本加工后的内容。
type aggregateAPIResult struct {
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

// aggregateData 是 B 收到的全部内容：命中的实例、约定参数、汇总字段与按顺序执行的结果列表。
type aggregateData struct {
	Portal       map[string]any       `json:"portal"`
	TokenSource  string               `json:"token_source"`
	StripQuery   []string             `json:"strip_query"`
	Identity     map[string]any       `json:"identity"`
	APIs         []aggregateAPIResult `json:"apis"`
	Verification verificationData     `json:"verification"`
	UserTable    userTableData        `json:"user_table"`
}

// aggregate：portal 直接命中实例，按 token_sources 取约定令牌，按接口顺序逐条请求，
// 把所有接口结果整理成列表返回给 B。没有 plan、catalog、路由分析与字段兜底。
func (s *Server) aggregate(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow(clientIP(r)) {
		writeJSON(w, http.StatusTooManyRequests, failure("PORTAL_RATE_LIMITED", "请求过于频繁"))
		return
	}
	var req struct {
		Request portal.RequestSnapshot `json:"request"`
		Account accountHint            `json:"account"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	portals, err := portal.LoadEnabled()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("PORTAL_CONFIG_ERROR", err.Error()))
		return
	}
	resolution, err := portal.ResolveRequest(portals, req.Request)
	if err != nil {
		s.logDebug(r.Context(), "aggregate_unresolved", fmt.Sprintf("reason=%q", err.Error()))
		writeUnresolvedAggregate(w, resolution, err)
		return
	}
	p := resolution.Portal
	if err := portal.EnsureStarterAPI(p); err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("PORTAL_CONFIG_ERROR", err.Error()))
		return
	}
	apis, err := portal.ListAPIs(p.Name)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("PORTAL_CONFIG_ERROR", err.Error()))
		return
	}
	s.logDebug(r.Context(), "aggregate_resolved", fmt.Sprintf("portal=%s token_source=%s token_fp=%s apis=%d",
		p.Name, resolution.TokenSource, fingerprint(resolution.Token), len(apis)))

	ctx := r.Context()
	results := make([]aggregateAPIResult, 0, len(apis))
	identity := make(map[string]any)
	// prev 只收先前成功且带结果脚本的接口产出；每次脚本执行拿到独立副本。
	prev := make(map[string]any)
	allOK := true
	for _, a := range apis {
		if !a.Enabled {
			continue
		}
		item := s.runAPI(ctx, p, a, req.Request, resolution, prev)
		failed := item.Error != "" || item.Status < http.StatusOK || item.Status >= http.StatusMultipleChoices
		if failed {
			allOK = false
		}
		// 只有配置了结果脚本的接口才把加工后的字段汇入 identity；
		// 没有脚本的接口只保留在 apis 列表里，避免原始响应污染页面变量池。
		if !failed && strings.TrimSpace(a.ResponseScript) != "" {
			output, overrides := splitScriptOutput(item.Output)
			item.Output = output
			if fields, ok := output.(map[string]any); ok {
				for key, value := range fields {
					if _, exists := identity[key]; !exists {
						identity[key] = value
					}
				}
			}
			for key, value := range overrides {
				identity[key] = value
			}
			prev[a.Name] = output
		}
		results = append(results, item)
	}
	if _, ok := identity["valid"].(bool); !ok {
		identity["valid"] = allOK && len(results) > 0
	}

	verification := buildVerification(identity)
	writeJSON(w, http.StatusOK, success(aggregateData{
		Portal:       portalSummary(p),
		TokenSource:  resolution.TokenSource,
		StripQuery:   resolution.StripQuery,
		Identity:     identity,
		APIs:         results,
		Verification: verification,
		UserTable:    s.buildUserTable(ctx, p, req.Account, identity, verification, results, prev),
	}))
	valid, _ := identity["valid"].(bool)
	s.logDebug(r.Context(), "aggregate_done", fmt.Sprintf("portal=%s apis=%d identity_valid=%t", p.Name, len(results), valid))
}

// runAPI 执行一条接口的两个环节：请求脚本组装 → Go 发请求 → 结果脚本加工。
func (s *Server) runAPI(ctx context.Context, p portal.Portal, a portal.PortalAPI, snapshot portal.RequestSnapshot, resolution portal.RequestResolution, prev map[string]any) (item aggregateAPIResult) {
	item = aggregateAPIResult{
		Name: a.Name, DisplayName: a.DisplayName,
		Targets:         append([]string{}, a.Targets...),
		RequestHeaders:  map[string]string{},
		ResponseHeaders: map[string]string{},
	}
	defer func() {
		s.logDebug(ctx, "api_call", fmt.Sprintf("portal=%s api=%s status=%d elapsed_ms=%d error=%q",
			p.Name, a.Name, item.Status, item.ElapsedMS, item.Error))
	}()
	call := a
	token := resolution.Token

	if strings.TrimSpace(a.RequestScript) != "" {
		buildCtx := scriptContext(p, a, resolution, prev)
		spec, err := s.scripts.Build(ctx, a.Name+".request", a.RequestScript, requestSnapshotMap(snapshot), buildCtx)
		if err != nil {
			item.Error = "请求脚本失败: " + sanitizeAggregateError(err, token)
			return item
		}
		headersJSON, err := json.Marshal(spec.Headers)
		if err != nil {
			item.Error = "请求脚本失败: 请求头无法编码"
			return item
		}
		// 脚本不指定 host 时沿用接口登记的「实际接口 host」覆盖；
		// 为空才会由 buildAPIRequest 回落到实例 base_url。
		baseURL := strings.TrimSpace(spec.BaseURL)
		if baseURL == "" {
			baseURL = a.BaseURL
		}
		call = portal.PortalAPI{
			Method: spec.Method, Path: spec.Path, BaseURL: baseURL,
			HeadersJSON: string(headersJSON), BodyTemplate: spec.Body,
		}
		if strings.TrimSpace(spec.Token) != "" {
			token = spec.Token
		}
	}

	debug, err := portal.InvokeAPI(ctx, p, call, token)
	// 出错时也要把「请求信息 / 请求头」带回去，否则失败的接口在调试台是黑箱。
	item.RequestMethod = debug.RequestMethod
	item.RequestURL = debug.RequestURL
	item.RequestBody = debug.RequestBody
	item.RequestPreview = debug.RequestPreview
	item.Status = debug.Status
	item.ElapsedMS = debug.ElapsedMS
	if debug.RequestHeaders != nil {
		item.RequestHeaders = debug.RequestHeaders
	}
	if debug.ResponseHeaders != nil {
		item.ResponseHeaders = debug.ResponseHeaders
	}
	if err != nil {
		sanitized := sanitizeAggregateError(err, token)
		log.Printf("level=error %s event=aggregate_api_failed portal=%s api=%s source=%s token_fp=%s err=%q",
			traceLogFields(ctx), p.Name, a.Name, resolution.TokenSource, fingerprint(token), sanitized)
		item.Error = sanitized
		return item
	}
	item.Body = maskTokenInBody(debug.Body, token)
	item.Truncated = debug.Truncated
	if debug.Status < http.StatusOK || debug.Status >= http.StatusMultipleChoices {
		item.Error = "上游返回 HTTP " + strconv.Itoa(debug.Status)
	}

	var parsed any
	_ = json.Unmarshal([]byte(item.Body), &parsed)
	response := map[string]any{
		"name": a.Name, "display_name": a.DisplayName,
		"status": debug.Status, "elapsed_ms": debug.ElapsedMS,
		"body": item.Body, "parsed": parsed, "error": item.Error,
	}
	if strings.TrimSpace(a.ResponseScript) != "" {
		handleCtx := scriptContext(p, a, resolution, prev)
		output, err := s.scripts.Handle(ctx, a.Name+".response", a.ResponseScript, response, handleCtx)
		if err != nil {
			if item.Error == "" {
				item.Error = "结果脚本失败: " + sanitizeAggregateError(err, token)
			}
			return item
		}
		item.Output = output
	} else {
		item.Output = parsed
		if parsed == nil && item.Body != "" {
			item.Output = item.Body
		}
	}
	return item
}

func scriptContext(p portal.Portal, a portal.PortalAPI, resolution portal.RequestResolution, prev map[string]any) map[string]any {
	thirdType, tenantID := p.ThirdType, p.TenantID
	if thirdType == "" {
		thirdType = "dataportal"
	}
	if tenantID == "" {
		tenantID = "0"
	}
	effectiveBase := strings.TrimSpace(a.BaseURL)
	if effectiveBase == "" {
		effectiveBase = strings.TrimSpace(p.BaseURL)
	}
	return map[string]any{
		"portal": p.Name, "instance_base_url": p.BaseURL, "base_url": effectiveBase,
		"token": resolution.Token, "token_param": portal.TokenParam(p),
		"token_source": resolution.TokenSource,
		"third_type":   thirdType, "tenant_id": tenantID,
		"name": a.Name, "method": a.Method, "path": a.Path,
		"reference_path": a.ReferencePath,
		"headers":        headersFromJSON(a.HeadersJSON), "body": a.BodyTemplate,
		"targets": append([]string{}, a.Targets...),
		"prev":    cloneJSONValue(prev),
	}
}

// splitScriptOutput 把结果脚本产出分成普通 output 与显式 identity 覆盖，
// 并让 _identity 既不进入 apis[].output，也不进入下一条接口的 ctx.prev。
func splitScriptOutput(value any) (any, map[string]any) {
	output := cloneJSONValue(value)
	fields, ok := output.(map[string]any)
	if !ok {
		return output, nil
	}
	overrides := make(map[string]any)
	if raw, exists := fields["_identity"]; exists {
		delete(fields, "_identity")
		if typed, ok := raw.(map[string]any); ok {
			overrides = typed
		}
	}
	return fields, overrides
}

// cloneJSONValue 给每段脚本一份独立副本，避免脚本改写 ctx.prev 影响后续接口。
func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = cloneJSONValue(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneJSONValue(item)
		}
		return out
	default:
		return value
	}
}

func requestSnapshotMap(snapshot portal.RequestSnapshot) map[string]any {
	stringsMap := func(src map[string]string) map[string]any {
		out := make(map[string]any, len(src))
		for key, value := range src {
			out[key] = value
		}
		return out
	}
	return map[string]any{
		"method": snapshot.Method, "url": snapshot.URL, "path": snapshot.Path,
		"query": stringsMap(snapshot.Query), "headers": stringsMap(snapshot.Headers),
		"cookies": stringsMap(snapshot.Cookies),
	}
}

func headersFromJSON(raw string) map[string]string {
	out := make(map[string]string)
	if strings.TrimSpace(raw) == "" {
		return out
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		for key, value := range parsed {
			out[key] = value
		}
	}
	return out
}

func portalSummary(p portal.Portal) map[string]any {
	if p.Name == "" {
		return nil
	}
	return map[string]any{"name": p.Name, "display_name": p.DisplayName, "kind": p.Kind}
}

func writeUnresolvedAggregate(w http.ResponseWriter, resolution portal.RequestResolution, err error) {
	reason := err.Error()
	if errors.Is(err, portal.ErrPortalParamMissing) {
		reason = "请求缺少 portal 参数或实例不存在"
	} else if errors.Is(err, portal.ErrTokenMissing) {
		reason = "未找到约定的令牌"
	}
	strip := resolution.StripQuery
	if len(strip) == 0 {
		strip = []string{"portal"}
	}
	identity := map[string]any{"valid": false, "reason": reason}
	writeJSON(w, http.StatusOK, success(aggregateData{
		Portal: portalSummary(resolution.Portal), TokenSource: resolution.TokenSource, StripQuery: strip,
		Identity: identity, APIs: []aggregateAPIResult{}, Verification: buildVerification(identity),
		UserTable: skippedUserTable(resolution.Portal.AccountMode, "验真未完成"),
	}))
}

func writeAggregateInvalid(w http.ResponseWriter, p portal.Portal, tokenSource string, strip []string, reason string) {
	if len(strip) == 0 {
		strip = []string{"portal"}
	}
	identity := map[string]any{"valid": false, "reason": reason}
	writeJSON(w, http.StatusOK, success(aggregateData{
		Portal: portalSummary(p), TokenSource: tokenSource, StripQuery: strip,
		Identity: identity, APIs: []aggregateAPIResult{}, Verification: buildVerification(identity),
		UserTable: skippedUserTable(p.AccountMode, "验真未完成"),
	}))
}

// validateScripts 只编译校验两段脚本草稿，不保存、不发请求。
func (s *Server) validateScripts(w http.ResponseWriter, r *http.Request) {
	var input struct {
		RequestScript  string `json:"request_script"`
		ResponseScript string `json:"response_script"`
		AccountRule    string `json:"account_rule"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if len(input.RequestScript) > scripts.MaxSourceBytes ||
		len(input.ResponseScript) > scripts.MaxSourceBytes ||
		len(input.AccountRule) > scripts.MaxSourceBytes {
		writeJSON(w, http.StatusBadRequest, failure("SCRIPT_INVALID", "脚本源码超限"))
		return
	}
	if err := s.scripts.Validate(r.Context(), "draft.request", scripts.RequestFunc, input.RequestScript); err != nil {
		writeJSON(w, http.StatusBadRequest, failure("SCRIPT_INVALID", err.Error()))
		return
	}
	if err := s.scripts.Validate(r.Context(), "draft.response", scripts.ResponseFunc, input.ResponseScript); err != nil {
		writeJSON(w, http.StatusBadRequest, failure("SCRIPT_INVALID", err.Error()))
		return
	}
	// 开户规则是实例级脚本；省略该字段时不校验（老调用方行为不变）。
	if err := s.scripts.Validate(r.Context(), "draft.account", scripts.AccountFunc, input.AccountRule); err != nil {
		writeJSON(w, http.StatusBadRequest, failure("SCRIPT_INVALID", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"valid": true}))
}
