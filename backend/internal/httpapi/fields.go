package httpapi

import (
	"fmt"
	"strings"
)

// fieldMeta 是身份字段的自描述。sql_key 由 WhoToken 决定，宿主不再维护字段注册表。
type fieldMeta struct {
	Value         any      `json:"value"`
	Type          string   `json:"type"`
	SQLKey        string   `json:"sql_key,omitempty"`
	LegacySQLKeys []string `json:"legacy_sql_keys,omitempty"`
	SQLEligible   bool     `json:"sql_eligible"`
	Trusted       bool     `json:"trusted"`
	Display       bool     `json:"display,omitempty"`
}

// verificationData 是宿主消费的动态字段信封；老版本宿主没有该字段时走固定字段兼容路径。
type verificationData struct {
	SchemaVersion int                  `json:"schema_version"`
	Status        string               `json:"status"`
	ReasonCode    string               `json:"reason_code"`
	Reason        string               `json:"reason"`
	Fields        map[string]fieldMeta `json:"fields"`
}

// defaultFieldMappings 是既有 __external_* / __portal_* 映射的唯一真源，全部由 WhoToken 维护。
var defaultFieldMappings = []struct {
	name   string
	sqlKey string
	legacy []string
	typ    string
}{
	{"portal", "__external_portal", []string{"__portal_portal"}, "string"},
	{"username", "__external_username", []string{"__portal_username"}, "string"},
	{"realname", "__external_realname", []string{"__portal_realname"}, "string"},
	{"display_name", "__external_display_name", nil, "string"},
	{"org_code", "__external_org_code", []string{"__portal_org_code"}, "string"},
	{"org_name", "__external_org_name", []string{"__portal_org_name"}, "string"},
	{"depart_ids", "__external_depart_ids", []string{"__portal_depart_ids"}, "string[]"},
	{"roles", "__external_roles", []string{"__portal_roles"}, "string[]"},
	{"page_route", "__external_page_route", []string{"__portal_page_route"}, "string"},
}

// buildVerification 把结果脚本汇入的 identity map 转成带自描述的动态字段信封。
// 所有业务语义（哪些字段进 SQL、进哪个 key、失败原因）都在这里决定。
func buildVerification(identity map[string]any) verificationData {
	valid, _ := identity["valid"].(bool)
	reason := plainString(identity["reason"])
	fields := make(map[string]fieldMeta)

	for _, mapping := range defaultFieldMappings {
		raw, exists := identity[mapping.name]
		if !exists {
			continue
		}
		value, typ, ok := normalizeField(mapping.typ, raw)
		if !ok {
			continue
		}
		fields[mapping.name] = fieldMeta{
			Value: value, Type: typ, SQLKey: mapping.sqlKey,
			LegacySQLKeys: append([]string(nil), mapping.legacy...),
			SQLEligible:   true, Trusted: true, Display: true,
		}
	}
	// display_name 历史上由 realname 回退 username，补成正式字段供 SQL 继续使用。
	if _, exists := fields["display_name"]; !exists {
		name := plainString(identity["realname"])
		if name == "" {
			name = plainString(identity["username"])
		}
		if name != "" {
			fields["display_name"] = fieldMeta{
				Value: name, Type: "string", SQLKey: "__external_display_name",
				SQLEligible: true, Trusted: true, Display: true,
			}
		}
	}
	// 其余字段原样保留，但未显式声明 sql_key，宿主默认只展示、不进 SQL。
	for key, raw := range identity {
		if key == "valid" || key == "reason" {
			continue
		}
		if _, exists := fields[key]; exists {
			continue
		}
		value, typ, ok := inferField(raw)
		if !ok {
			continue
		}
		fields[key] = fieldMeta{Value: value, Type: typ, Trusted: true, Display: true}
	}

	status, code := "ok", "OK"
	if !valid {
		status, code = "failed", "TOKEN_INVALID"
		if reason == "" {
			reason = "门户判定令牌无效"
		}
	}
	if valid && plainString(identity["username"]) == "" {
		status, code = "failed", "IDENTITY_USER_MISSING"
		reason = "门户验真通过但未返回用户名"
	}
	return verificationData{
		SchemaVersion: 1,
		Status:        status,
		ReasonCode:    code,
		Reason:        reason,
		Fields:        fields,
	}
}

func plainString(raw any) string {
	switch value := raw.(type) {
	case string:
		return strings.TrimSpace(value)
	case []any:
		if len(value) > 0 {
			return plainString(value[0])
		}
	case nil:
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(value))
	}
	return ""
}

func normalizeField(typ string, raw any) (any, string, bool) {
	switch typ {
	case "string":
		value := plainString(raw)
		if raw == nil {
			return "", "string", true
		}
		if _, ok := raw.(map[string]any); ok {
			return nil, "", false
		}
		return value, "string", true
	case "string[]":
		var items []string
		switch value := raw.(type) {
		case nil:
			items = []string{}
		case string:
			for _, part := range strings.Split(value, ",") {
				if part = strings.TrimSpace(part); part != "" {
					items = append(items, part)
				}
			}
		case []string:
			for _, part := range value {
				if part = strings.TrimSpace(part); part != "" {
					items = append(items, part)
				}
			}
		case []any:
			for _, item := range value {
				if part := plainString(item); part != "" {
					items = append(items, part)
				}
			}
		default:
			return nil, "", false
		}
		if items == nil {
			items = []string{}
		}
		return items, "string[]", true
	default:
		return inferField(raw)
	}
}

func inferField(raw any) (any, string, bool) {
	switch value := raw.(type) {
	case nil:
		return nil, "null", true
	case string:
		return value, "string", true
	case bool:
		return value, "bool", true
	case float64, int, int64:
		return value, "number", true
	case []string:
		return value, "string[]", true
	case []any:
		items := make([]string, 0, len(value))
		for _, item := range value {
			if part := plainString(item); part != "" {
				items = append(items, part)
			}
		}
		return items, "string[]", true
	case map[string]any:
		return value, "object", true
	default:
		return nil, "", false
	}
}
