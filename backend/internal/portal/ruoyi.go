package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// KindRuoYi RuoYi 系门户插件（getInfo + Bearer 验真）。
const KindRuoYi = "ruoyi"

func init() { registerProvider(KindRuoYi, ruoyiProvider{}) }

type ruoyiProvider struct{}

func (ruoyiProvider) Normalize(p *Portal) error {
	if p.IntrospectPath == "" {
		p.IntrospectPath = "/getInfo"
	}
	return nil
}

type ruoyiResult struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	User struct {
		UserName string `json:"userName"`
		NickName string `json:"nickName"`
		Dept     struct {
			DeptID   int64  `json:"deptId"`
			DeptName string `json:"deptName"`
		} `json:"dept"`
	} `json:"user"`
	Roles []string `json:"roles"`
}

func (ruoyiProvider) Introspect(ctx context.Context, p Portal, token string) (Identity, error) {
	path := p.IntrospectPath
	if path == "" {
		path = "/getInfo"
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(p.TimeoutMS)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL+path, nil)
	if err != nil {
		return Identity{}, fmt.Errorf("构造验真请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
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
	var parsed ruoyiResult
	if json.Unmarshal(body, &parsed) != nil {
		if resp.StatusCode != http.StatusOK {
			return Identity{}, fmt.Errorf("门户验真接口返回 HTTP %d", resp.StatusCode)
		}
		return Identity{}, fmt.Errorf("门户响应非预期格式")
	}
	if parsed.Code != http.StatusOK {
		return Identity{Reason: sanitizeReason(parsed.Msg)}, nil
	}
	if parsed.User.UserName == "" {
		return Identity{Reason: "门户未返回用户名"}, nil
	}
	id := Identity{
		Valid:    true,
		Username: parsed.User.UserName,
		Realname: parsed.User.NickName,
		OrgName:  parsed.User.Dept.DeptName,
		Roles:    parsed.Roles,
	}
	if parsed.User.Dept.DeptID > 0 {
		id.OrgCode = strconv.FormatInt(parsed.User.Dept.DeptID, 10)
	}
	return id, nil
}
