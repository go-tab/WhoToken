// Package portal 提供配置驱动的外部门户令牌验真（introspection）。
//
// 本包只回答「这个令牌是谁」，并按实例上用户配置的方式整理用户信息表；
// 不签发任何宿主会话、不写宿主账号库、不判断宿主权限：
// 目标地址、路径模板、参数来自 YAML demo 配置或 SQLite 可编辑配置。
package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	configDirName = "portals.d"
	envConfigKey  = "WHOTOKEN_CONFIG"

	SourceYAML   = "yaml"
	SourceSQLite = "sqlite"

	// 账号对接方式：默认不生成用户信息表；mapped 按字段对照表、rule 按开户规则脚本生成。
	AccountModeNone   = "none"
	AccountModeMapped = "mapped"
	AccountModeRule   = "rule"
)

// Portal 一个外部门户接线。
// Category 是产品分类标签，Name 是具体实例名；Source 表示配置来源。
type Portal struct {
	Name           string   `yaml:"name"`
	DisplayName    string   `yaml:"display_name"`
	Category       string   `yaml:"category"`
	Enabled        bool     `yaml:"enabled"`
	BaseURL        string   `yaml:"base_url"`
	IntrospectPath string   `yaml:"introspect_path"`
	TokenSources   []string `yaml:"token_sources" json:"token_sources"`
	ThirdType      string   `yaml:"third_type"`
	TenantID       string   `yaml:"tenant_id"`
	TimeoutMS      int      `yaml:"timeout_ms"`
	Kind           string   `yaml:"kind"`
	ExtraJSON      string   `yaml:"extra_json"`
	AccountMode    string   `yaml:"account_mode"`
	AccountRule    string   `yaml:"account_rule"`
	AccountMapping string   `yaml:"account_mapping"`
	Source         string   `yaml:"-"`
	Tested         bool     `yaml:"-" json:"tested"`
}

type portalYAML struct {
	Portal `yaml:",inline"`
	Tested *bool `yaml:"tested"`
}

type Config struct {
	Portals []portalYAML `yaml:"portals"`
}

const portalParamKey = "portal"

var (
	// ErrPortalParamMissing 表示原始请求里没有 portal 参数。
	ErrPortalParamMissing = errors.New("请求缺少 portal 参数")
	// ErrTokenMissing 表示按实例的 token_sources 没找到令牌。
	ErrTokenMissing = errors.New("未找到约定的令牌")
)

// RequestSnapshot 是 B 转发过来的原始请求快照。
type RequestSnapshot struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Path    string            `json:"path"`
	Query   map[string]string `json:"query"`
	Headers map[string]string `json:"headers"`
	Cookies map[string]string `json:"cookies"`
}

// RequestResolution 是「portal 直连 + 约定令牌」的解析结果，不做任何路由分析。
type RequestResolution struct {
	Portal      Portal
	Token       string
	TokenSource string
	StripQuery  []string
}

// LoadAll 合并 YAML 与 SQLite 配置。
// 同名 YAML 由后加载的文件覆盖；同名 SQLite 最终覆盖 YAML，并保留来源标记。
func LoadAll() ([]Portal, error) {
	yamlPortals, err := loadYAML()
	if err != nil {
		return nil, err
	}
	sqlitePortals, err := loadSQLite()
	if err != nil {
		return nil, err
	}

	merged := make([]Portal, 0, len(yamlPortals)+len(sqlitePortals))
	index := make(map[string]int, len(yamlPortals)+len(sqlitePortals))
	for _, p := range yamlPortals {
		p.Source = SourceYAML
		if i, ok := index[p.Name]; ok {
			merged[i] = p
			continue
		}
		index[p.Name] = len(merged)
		merged = append(merged, p)
	}
	for _, p := range sqlitePortals {
		p.Source = SourceSQLite
		if i, ok := index[p.Name]; ok {
			merged[i] = p
			continue
		}
		index[p.Name] = len(merged)
		merged = append(merged, p)
	}

	sort.Slice(merged, func(i, j int) bool { return merged[i].Name < merged[j].Name })
	return merged, nil
}

// LoadEnabled 返回启用且校验通过的门户（name → Portal）。
func LoadEnabled() (map[string]Portal, error) {
	all, err := LoadAll()
	if err != nil {
		return nil, err
	}
	out := make(map[string]Portal)
	for _, p := range all {
		if !p.Enabled {
			continue
		}
		out[p.Name] = p
	}
	return out, nil
}

func loadYAML() ([]Portal, error) {
	var out []Portal
	for _, src := range findConfigSources() {
		data, err := os.ReadFile(src.path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", src.tag, err)
		}
		var cfg Config
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", src.tag, err)
		}
		for _, item := range cfg.Portals {
			p := item.Portal
			p.Source = SourceYAML
			if item.Tested == nil {
				p.Tested = true
			} else {
				p.Tested = *item.Tested
			}
			p.Name = strings.TrimSpace(p.Name)
			p.Kind = strings.TrimSpace(p.Kind)
			p.Category = strings.TrimSpace(p.Category)
			if p.Category == "" {
				p.Category = defaultCategory(p.Kind)
			}
			if p.TimeoutMS <= 0 {
				p.TimeoutMS = 5000
			}
			if strings.TrimSpace(p.ExtraJSON) == "" {
				p.ExtraJSON = "{}"
			}
			if strings.TrimSpace(p.AccountMode) == "" {
				p.AccountMode = AccountModeNone
			}
			if strings.TrimSpace(p.AccountMapping) == "" {
				p.AccountMapping = "{}"
			}
			if p.Enabled {
				if err := normalize(&p); err != nil {
					return nil, fmt.Errorf("%s: portal %q: %w", src.tag, p.Name, err)
				}
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// normalizeJSONObject 把配置字符串统一成紧凑的 JSON 对象；空串视为 {}。
func normalizeJSONObject(label, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "{}", nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(value), &parsed); err != nil {
		return "", fmt.Errorf("%s 必须是 JSON 对象: %w", label, err)
	}
	encoded, err := json.Marshal(parsed)
	if err != nil {
		return "", fmt.Errorf("%s 格式错误: %w", label, err)
	}
	return string(encoded), nil
}

func normalize(p *Portal) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("name 不能为空")
	}
	u, err := url.Parse(strings.TrimSpace(p.BaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("base_url 非法: %q", p.BaseURL)
	}
	p.BaseURL = strings.TrimRight(u.String(), "/")
	p.Kind = strings.TrimSpace(p.Kind)
	if p.Kind == "" {
		p.Kind = KindJeecg
	}
	p.Category = strings.TrimSpace(p.Category)
	if p.Category == "" {
		p.Category = defaultCategory(p.Kind)
	}
	prov, ok := providerFor(p.Kind)
	if !ok {
		return fmt.Errorf("kind 未注册: %q（已注册: %s）", p.Kind, strings.Join(providerKinds(), ", "))
	}
	if err := prov.Normalize(p); err != nil {
		return err
	}
	if p.TimeoutMS <= 0 {
		p.TimeoutMS = 5000
	}
	if strings.TrimSpace(p.ExtraJSON) == "" {
		p.ExtraJSON = "{}"
	}
	mapping, err := normalizeJSONObject("account_mapping", p.AccountMapping)
	if err != nil {
		return err
	}
	p.AccountMapping = mapping
	p.AccountMode = strings.ToLower(strings.TrimSpace(p.AccountMode))
	if p.AccountMode == "" {
		p.AccountMode = AccountModeNone
	}
	switch p.AccountMode {
	case AccountModeNone, AccountModeMapped, AccountModeRule:
	default:
		return fmt.Errorf("account_mode 非法: %q（可用: none / mapped / rule）", p.AccountMode)
	}
	if len(p.AccountRule) > maxScriptBytes {
		return fmt.Errorf("account_rule 源码最多 %d 字节", maxScriptBytes)
	}
	sources, err := normalizeTokenSources(p.TokenSources)
	if err != nil {
		return err
	}
	p.TokenSources = sources
	return nil
}

func normalizeTokenSources(values []string) ([]string, error) {
	if len(values) == 0 {
		return []string{"query:jeecgtoken"}, nil
	}
	if len(values) > 8 {
		return nil, fmt.Errorf("token_sources 最多配置 8 项")
	}
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, raw := range values {
		source := strings.ToLower(strings.TrimSpace(raw))
		parts := strings.SplitN(source, ":", 2)
		if len(parts) != 2 || parts[1] == "" {
			return nil, fmt.Errorf("token_source %q 格式应为 query/header/cookie:名称", raw)
		}
		switch parts[0] {
		case "query", "header", "cookie":
		default:
			return nil, fmt.Errorf("token_source %q 的来源只支持 query/header/cookie", raw)
		}
		if strings.ContainsAny(parts[1], " \t\r\n") {
			return nil, fmt.Errorf("token_source %q 的名称不能含空白", raw)
		}
		if seen[source] {
			continue
		}
		seen[source] = true
		out = append(out, source)
	}
	if len(out) == 0 {
		return []string{"query:jeecgtoken"}, nil
	}
	return out, nil
}

// ResolveRequest 直接按 query.portal 命中实例，再按约定的 token_sources 取令牌。
// portal 是 A 与 C 约定好的，不需要 catalog、plan 或任何路由推测。
func ResolveRequest(portals map[string]Portal, req RequestSnapshot) (RequestResolution, error) {
	name := strings.TrimSpace(req.Query[portalParamKey])
	if name == "" {
		return RequestResolution{StripQuery: []string{portalParamKey}}, ErrPortalParamMissing
	}
	p, ok := portals[name]
	if !ok || !p.Enabled {
		return RequestResolution{StripQuery: []string{portalParamKey}}, ErrPortalParamMissing
	}
	token, source, err := tokenFromRequest(p, req)
	if err != nil {
		return RequestResolution{Portal: p, StripQuery: stripParamsFor(p)}, err
	}
	return RequestResolution{
		Portal:      p,
		Token:       token,
		TokenSource: source,
		StripQuery:  stripParamsFor(p),
	}, nil
}

func tokenFromRequest(p Portal, req RequestSnapshot) (string, string, error) {
	for _, raw := range p.TokenSources {
		source := strings.ToLower(strings.TrimSpace(raw))
		parts := strings.SplitN(source, ":", 2)
		if len(parts) != 2 {
			continue
		}
		var value string
		switch parts[0] {
		case "query":
			value = req.Query[parts[1]]
		case "header":
			value = headerValue(req.Headers, parts[1])
		case "cookie":
			value = req.Cookies[parts[1]]
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if len(value) > 4096 {
			return "", "", fmt.Errorf("令牌过长")
		}
		return value, source, nil
	}
	return "", "", ErrTokenMissing
}

func stripParamsFor(p Portal) []string {
	out := []string{portalParamKey}
	seen := map[string]bool{portalParamKey: true}
	for _, raw := range p.TokenSources {
		parts := strings.SplitN(strings.ToLower(strings.TrimSpace(raw)), ":", 2)
		if len(parts) != 2 || parts[0] != "query" || seen[parts[1]] {
			continue
		}
		seen[parts[1]] = true
		out = append(out, parts[1])
	}
	return out
}

func headerValue(headers map[string]string, name string) string {
	want := strings.ToLower(name)
	for key, value := range headers {
		if strings.ToLower(key) == want {
			return value
		}
	}
	return ""
}

// TokenParam 返回约定给 A 的令牌参数名，供请求脚本的 ctx.token_param 与页面展示使用。
func TokenParam(p Portal) string {
	for _, raw := range p.TokenSources {
		parts := strings.SplitN(strings.ToLower(strings.TrimSpace(raw)), ":", 2)
		if len(parts) == 2 && parts[0] == "query" && parts[1] != "" {
			return parts[1]
		}
	}
	return "jeecgtoken"
}

func defaultCategory(kind string) string {
	switch strings.TrimSpace(kind) {
	case "", KindJeecg:
		return "jeecgboot"
	case KindRuoYi:
		return "ruoyi"
	default:
		return strings.TrimSpace(kind)
	}
}

type configSource struct {
	path string
	tag  string
}

func findConfigSources() []configSource {
	if fromEnv := strings.TrimSpace(os.Getenv(envConfigKey)); fromEnv != "" {
		return sourcesAt(fromEnv)
	}
	if cwd, err := os.Getwd(); err == nil {
		if sources := sourcesInConfigDir(filepath.Join(cwd, "config")); len(sources) > 0 {
			return sources
		}
	}
	if exePath, err := os.Executable(); err == nil {
		if sources := sourcesInConfigDir(filepath.Join(filepath.Dir(exePath), "config")); len(sources) > 0 {
			return sources
		}
	}
	return nil
}

func sourcesInConfigDir(configDir string) []configSource {
	dir := filepath.Join(configDir, configDirName)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return sourcesAt(dir)
	}
	return nil
}

func sourcesAt(path string) []configSource {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	if !info.IsDir() {
		return []configSource{{path: path, tag: filepath.Base(path)}}
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil
	}
	var out []configSource
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml") {
			out = append(out, configSource{path: filepath.Join(path, name), tag: name})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].tag < out[j].tag })
	return out
}
