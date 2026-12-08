package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// KindJeecg JeecgBoot 系门户插件（thirdLogin 验真路径）。
const KindJeecg = "jeecg"

func init() { registerProvider(KindJeecg, jeecgProvider{}) }

type jeecgProvider struct{}

func (jeecgProvider) Normalize(p *Portal) error {
	if !strings.Contains(p.IntrospectPath, "{token}") {
		return fmt.Errorf("introspect_path 必须包含 {token} 占位符")
	}
	if p.ThirdType == "" {
		p.ThirdType = "dataportal"
	}
	if p.TenantID == "" {
		p.TenantID = "0"
	}
	return nil
}

type upstreamResult struct {
	Success bool   `json:"success"`
	Code    int    `json:"code"`
	Message string `json:"message"`
	Result  struct {
		UserInfo struct {
			Username  string   `json:"username"`
			Realname  string   `json:"realname"`
			OrgCode   string   `json:"orgCode"`
			DepartIds string   `json:"departIds"`
			Roles     []string `json:"roles"`
		} `json:"userInfo"`
	} `json:"result"`
}

func (jeecgProvider) Introspect(ctx context.Context, p Portal, token string) (Identity, error) {
	endpoint := p.BaseURL + strings.NewReplacer(
		"{token}", url.PathEscape(token),
		"{thirdType}", url.PathEscape(p.ThirdType),
		"{tenantId}", url.PathEscape(p.TenantID),
	).Replace(p.IntrospectPath)

	ctx, cancel := context.WithTimeout(ctx, time.Duration(p.TimeoutMS)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Identity{}, fmt.Errorf("构造验真请求失败: %w", err)
	}
	for key, value := range TraceHeaders(ctx) {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Identity{}, fmt.Errorf("门户不可达: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Identity{}, fmt.Errorf("读取门户响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var denied upstreamResult
		if json.Unmarshal(body, &denied) == nil && (denied.Message != "" || denied.Code != 0) {
			return Identity{Reason: sanitizeReason(denied.Message)}, nil
		}
		return Identity{}, fmt.Errorf("门户验真接口返回 HTTP %d", resp.StatusCode)
	}
	var parsed upstreamResult
	if err := json.Unmarshal(body, &parsed); err != nil {
		return Identity{}, fmt.Errorf("门户响应非预期格式: %w", err)
	}
	if !parsed.Success || parsed.Code != http.StatusOK {
		return Identity{Reason: sanitizeReason(parsed.Message)}, nil
	}
	u := parsed.Result.UserInfo
	if u.Username == "" {
		return Identity{Reason: "门户未返回用户名"}, nil
	}
	return Identity{
		Valid:     true,
		Username:  u.Username,
		Realname:  u.Realname,
		OrgCode:   u.OrgCode,
		DepartIDs: u.DepartIds,
		Roles:     u.Roles,
	}, nil
}
