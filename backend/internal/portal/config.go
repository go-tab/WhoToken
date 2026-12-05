// Package portal 提供配置驱动的外部门户令牌验真（introspection）。
//
// 本包只回答「这个令牌是谁」，不签发任何宿主会话、不做账号映射：
// 目标地址、路径模板、参数来自 YAML demo 配置或 SQLite 可编辑配置。
package portal

import (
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
)

// Portal 一个外部门户接线。
// Category 是产品分类标签，Name 是具体实例名；Source 表示配置来源。
type Portal struct {
	Name           string `yaml:"name"`
	DisplayName    string `yaml:"display_name"`
	Category       string `yaml:"category"`
	Enabled        bool   `yaml:"enabled"`
	BaseURL        string `yaml:"base_url"`
	IntrospectPath string `yaml:"introspect_path"`
	ThirdType      string `yaml:"third_type"`
	TenantID       string `yaml:"tenant_id"`
	TimeoutMS      int    `yaml:"timeout_ms"`
	Kind           string `yaml:"kind"`
	ExtraJSON      string `yaml:"extra_json"`
	Source         string `yaml:"-"`
}

type Config struct {
	Portals []Portal `yaml:"portals"`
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
		for _, p := range cfg.Portals {
			p.Source = SourceYAML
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
	return nil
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
