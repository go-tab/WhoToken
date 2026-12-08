package portal

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
)

// 接口模板：新增实例或点击「套用模板」时，按 kind 生成一份默认接口列表。
// 每条接口都带两段脚本：请求环节取约定令牌并组装请求，结果环节把响应加工成 B 要的字段。
// 脚本可以留空：留空时 C 直接用登记的 method/path/headers/body 发请求，结果原样返回。

const defaultRequestScript = `function build(request, ctx) {
  // 约定：A 在 URL 上带 portal=<实例名> 与 <ctx.token_param>=<JWT>。
  // 这里只负责把令牌取出来，组装这一条接口的请求；真正的 HTTP 由 C 发出。
  var token = (request.query || {})[ctx.token_param] || ctx.token || '';
  return {
    token: token,
    method: ctx.method,
    path: ctx.path,
    headers: ctx.headers,
    body: ctx.body
  };
}`

const passthroughResponseScript = `function handle(response, ctx) {
  // 不需要加工时，把这一条接口的解析结果原样交给 B。
  return response.parsed;
}`

const jeecgIntrospectResponseScript = `function handle(response, ctx) {
  var r = response.parsed || {};
  var u = (r.result && r.result.userInfo) || r.userInfo || {};
  // JeecgBoot 失败时会返回 success:true 但 code=401，必须一起看。
  var code = Number(r.code);
  var valid = response.status >= 200 && response.status < 300 && r.success === true
    && (isNaN(code) || code === 200 || code === 0);
  var out = {
    valid: valid,
    username: u.username || '',
    realname: u.realname || '',
    org_code: u.orgCode || '',
    depart_ids: u.departIds || '',
    roles: u.roles || []
  };
  if (!valid) out.reason = r.message || r.msg || '门户判定令牌无效';
  return out;
}`

const jeecgSectionResponseScript = `function handle(response, ctx) {
  var r = (response.parsed && response.parsed.result) || response.parsed || {};
  return {
    username: r.sysUserCode || r.username || '',
    realname: r.sysUserName || r.realname || '',
    org_name: r.sysOrgName || r.orgName || ''
  };
}`

const jeecgPermissionResponseScript = `function handle(response, ctx) {
  var r = (response.parsed && response.parsed.result) || response.parsed || {};
  return { permissions: r.allAuth || r.auth || r.codeList || [] };
}`

const ruoyiIntrospectResponseScript = `function handle(response, ctx) {
  var r = response.parsed || {};
  var u = r.user || {};
  var valid = response.status >= 200 && response.status < 300 && r.code === 200;
  var out = {
    valid: valid,
    username: u.userName || u.username || '',
    realname: u.nickName || u.realname || '',
    roles: r.roles || []
  };
  if (!valid) out.reason = r.msg || '门户判定令牌无效';
  return out;
}`

// TemplateAPIs 返回某个实例按模板生成的默认接口列表（按 sort_order 顺序）。
// 每条接口的「对标接口」就是模板标准路径，「实际接口」默认与它一致。
func TemplateAPIs(p Portal) []PortalAPI {
	path := strings.TrimSpace(p.IntrospectPath)
	if path == "" {
		path = "/getInfo"
	}
	base := []PortalAPI{
		{
			Name:           "introspect",
			DisplayName:    "令牌验真",
			Purpose:        "验真",
			Targets:        append([]string{}, defaultIntrospectTargets...),
			Method:         http.MethodGet,
			Path:           path,
			HeadersJSON:    `{}`,
			RequestScript:  defaultRequestScript,
			ResponseScript: jeecgIntrospectResponseScript,
			Description:    "由模板生成：请求脚本取约定令牌，结果脚本提炼身份字段。",
			Enabled:        true,
			SortOrder:      0,
		},
	}
	switch p.Kind {
	case KindRuoYi:
		base[0].HeadersJSON = `{"Authorization":"Bearer {token}"}`
		base[0].ResponseScript = ruoyiIntrospectResponseScript
		base[0].Targets = []string{"valid", "username", "realname", "roles"}
		base = append(base, PortalAPI{
			Name:           "routers",
			DisplayName:    "菜单路由",
			Purpose:        "权限",
			Targets:        []string{"routers"},
			Method:         http.MethodGet,
			Path:           "/getRouters",
			HeadersJSON:    `{"Authorization":"Bearer {token}"}`,
			RequestScript:  defaultRequestScript,
			ResponseScript: passthroughResponseScript,
			Description:    "由 ruoyi 模板生成：补充菜单路由。",
			Enabled:        true,
			SortOrder:      10,
		})
	default:
		base = append(base,
			PortalAPI{
				Name:           "user-section-info",
				DisplayName:    "当前用户摘要",
				Purpose:        "身份",
				Targets:        []string{"username", "realname", "org_name"},
				Method:         http.MethodGet,
				Path:           "/sys/user/getUserSectionInfoByToken",
				HeadersJSON:    `{"X-Access-Token":"{token}"}`,
				RequestScript:  defaultRequestScript,
				ResponseScript: jeecgSectionResponseScript,
				Description:    "由 jeecg 模板生成：补充组织名等字段。",
				Enabled:        true,
				SortOrder:      10,
			},
			PortalAPI{
				Name:           "permission-menu",
				DisplayName:    "菜单与按钮权限",
				Purpose:        "权限",
				Targets:        []string{"permissions"},
				Method:         http.MethodGet,
				Path:           "/sys/permission/getUserPermissionByToken",
				HeadersJSON:    `{"X-Access-Token":"{token}"}`,
				RequestScript:  defaultRequestScript,
				ResponseScript: jeecgPermissionResponseScript,
				Description:    "由 jeecg 模板生成：补充权限码。",
				Enabled:        true,
				SortOrder:      20,
			},
		)
	}
	for i := range base {
		if base[i].ReferencePath == "" {
			base[i].ReferencePath = base[i].Path
		}
	}
	return base
}

// ApplyTemplate 用实例 kind 对应的默认接口列表替换该实例的全部接口登记。
func ApplyTemplate(p Portal) ([]PortalAPI, error) {
	db, err := openDB()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	items := TemplateAPIs(p)
	tx, err := db.Begin()
	if err != nil {
		return nil, fmt.Errorf("开启模板事务失败: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM portal_apis WHERE portal_name = ?`, p.Name); err != nil {
		return nil, fmt.Errorf("清理旧接口失败: %w", err)
	}
	for _, item := range items {
		if _, err := tx.Exec(`INSERT INTO portal_apis
			(portal_name, name, display_name, purpose, targets, method, path, reference_path, base_url,
			 headers_json, body_template, request_script, response_script, description, enabled, sort_order, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
			p.Name, item.Name, item.DisplayName, item.Purpose, encodeTargets(item.Targets),
			item.Method, item.Path, item.ReferencePath, item.BaseURL, item.HeadersJSON, item.BodyTemplate,
			item.RequestScript, item.ResponseScript, item.Description, item.SortOrder, nowString()); err != nil {
			return nil, fmt.Errorf("写入模板接口 %q 失败: %w", item.Name, err)
		}
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, "starter_api:"+p.Name, nowString()); err != nil {
		return nil, fmt.Errorf("写入接口初始化标记失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交模板接口失败: %w", err)
	}
	return ListAPIs(p.Name)
}

// backfillStarterScripts 给旧版本已有的接口补上默认脚本，升级后仍能按两段脚本跑通。
func backfillStarterScripts(db *sql.DB) error {
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE portal_apis SET request_script = ? WHERE request_script = ''`, []any{defaultRequestScript}},
		{`UPDATE portal_apis SET response_script = ? WHERE response_script = '' AND headers_json LIKE '%Authorization%'`, []any{ruoyiIntrospectResponseScript}},
		{`UPDATE portal_apis SET response_script = ? WHERE response_script = ''`, []any{jeecgIntrospectResponseScript}},
	} {
		if _, err := db.Exec(stmt.sql, stmt.args...); err != nil {
			return err
		}
	}
	return nil
}

func starterResponseScript(kind string) string {
	if kind == KindRuoYi {
		return ruoyiIntrospectResponseScript
	}
	return jeecgIntrospectResponseScript
}
