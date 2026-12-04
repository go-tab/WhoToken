package portal

import (
	"context"
	"fmt"
	"strings"
)

// Identity 归一后的门户验真结论。Valid=false 时 Reason 说明原因（不含令牌原文）。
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

// Provider 门户插件接口：一种门户产品一个实现。
type Provider interface {
	Normalize(p *Portal) error
	// Introspect 把令牌交给门户验真并归一；error 仅表示传输/配置层失败。
	Introspect(ctx context.Context, p Portal, token string) (Identity, error)
}

// Introspect 按插件类型分发验真。门户给出的「无效」结论通过 Identity.Valid=false 表达。
// 任何日志与错误信息都不得携带令牌原文。
func Introspect(ctx context.Context, p Portal, token string) (Identity, error) {
	if strings.Count(token, ".") != 2 || len(token) > 4096 {
		return Identity{Reason: "malformed token"}, nil
	}
	prov, ok := providerFor(p.Kind)
	if !ok {
		return Identity{}, fmt.Errorf("未注册的门户插件类型: %q", p.Kind)
	}
	return prov.Introspect(ctx, p, token)
}

func sanitizeReason(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return "门户判定令牌无效"
	}
	if len(msg) > 200 {
		return msg[:200]
	}
	return msg
}
