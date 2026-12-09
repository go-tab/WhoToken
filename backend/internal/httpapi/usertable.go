package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-tab/whotoken/backend/internal/portal"
)

// accountHint 是宿主在聚合请求里带的场景标注：只说明「这次要不要建号」，
// scene 是宿主自己的场景名，本服务不解释、不据此改变验真行为。
type accountHint struct {
	Needed bool   `json:"needed"`
	Scene  string `json:"scene"`
}

// userTableData 是用户信息表及其生成状态。fields 的字段名由实例配置决定。
type userTableData struct {
	Status string         `json:"status"`
	Mode   string         `json:"mode"`
	Fields map[string]any `json:"fields"`
	Reason string         `json:"reason"`
}

func skippedUserTable(mode, reason string) userTableData {
	if strings.TrimSpace(mode) == "" {
		mode = portal.AccountModeNone
	}
	return userTableData{Status: "skipped", Mode: mode, Fields: map[string]any{}, Reason: reason}
}

func failedUserTable(mode string, err error) userTableData {
	return userTableData{Status: "failed", Mode: mode, Fields: map[string]any{}, Reason: err.Error()}
}

// buildUserTable 按实例上用户配置的账号对接方式生成用户信息表。
// 生成失败只影响本字段，identity / verification / apis 与 HTTP 状态都不变。
func (s *Server) buildUserTable(ctx context.Context, p portal.Portal, hint accountHint,
	identity map[string]any, verification verificationData, apis []aggregateAPIResult, prev map[string]any) userTableData {
	mode := p.AccountMode
	if strings.TrimSpace(mode) == "" {
		mode = portal.AccountModeNone
	}
	if !hint.Needed {
		return skippedUserTable(mode, "宿主未标注需要建号")
	}
	if mode == portal.AccountModeNone {
		return skippedUserTable(mode, "实例未启用账号对接")
	}
	valid, _ := identity["valid"].(bool)
	if !valid {
		return skippedUserTable(mode, "验真未通过")
	}

	scriptCtx := map[string]any{
		"portal":         p.Name,
		"instance_kind":  p.Kind,
		"account_mode":   mode,
		"account_scene":  hint.Scene,
		"identity":       identity,
		"verification":   jsonValue(verification),
		"apis":           jsonValue(apis),
		"prev":           prev,
	}

	switch mode {
	case portal.AccountModeMapped:
		fields, err := mappedUserTable(p, identity)
		if err != nil {
			return failedUserTable(mode, err)
		}
		cleaned, ok := s.scripts.Sanitize(fields).(map[string]any)
		if !ok {
			return failedUserTable(mode, fmt.Errorf("字段对照表产出不是对象"))
		}
		return userTableData{Status: "ok", Mode: mode, Fields: cleaned}
	case portal.AccountModeRule:
		if strings.TrimSpace(p.AccountRule) == "" {
			return failedUserTable(mode, fmt.Errorf("未配置开户规则"))
		}
		fields, err := s.scripts.Account(ctx, p.Name+".account", p.AccountRule, scriptCtx)
		if err != nil {
			return failedUserTable(mode, err)
		}
		return userTableData{Status: "ok", Mode: mode, Fields: fields}
	default:
		return failedUserTable(mode, fmt.Errorf("账号对接方式非法: %q", mode))
	}
}

// mappedUserTable 按字段对照表从验真身份字段取值；"固定值::xxx" 表示写死常量。
func mappedUserTable(p portal.Portal, identity map[string]any) (map[string]any, error) {
	var mapping map[string]string
	if err := json.Unmarshal([]byte(p.AccountMapping), &mapping); err != nil {
		return nil, fmt.Errorf("account_mapping 不是字符串到字符串的 JSON 对象: %w", err)
	}
	source := make(map[string]any, len(identity)+1)
	for key, value := range identity {
		source[key] = value
	}
	source["portal"] = p.Name
	fields := make(map[string]any, len(mapping))
	for key, from := range mapping {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if strings.HasPrefix(from, "固定值::") {
			fields[key] = strings.TrimPrefix(from, "固定值::")
			continue
		}
		if value, ok := source[strings.TrimSpace(from)]; ok {
			fields[key] = value
		}
	}
	return fields, nil
}

// jsonValue 把 Go 结构转成普通 JSON 值，供脚本 ctx 使用（避免暴露 Go 字段名）。
func jsonValue(value any) any {
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return out
}
