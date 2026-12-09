// Package scripts 提供接口级 JavaScript 脚本的受限执行。
//
// 与旧的全局规则不同：这里没有 plan / catalog / summarize，也不决定实例路由。
// 每条接口最多两段脚本：
//   - build(request, ctx)：从请求镜像里取约定的令牌，产出这一条接口的请求定义；
//   - handle(response, ctx)：把这一条接口的返回值加工成想要的形状。
//
// 脚本只做纯计算；HTTP 调用、超时、打码与失败隔离仍由 Go 负责。
package scripts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

const (
	// MaxSourceBytes 是单段脚本的源码上限。
	MaxSourceBytes = 32 << 10
	// RequestFunc / ResponseFunc 是两段脚本必须导出的函数名；
	// AccountFunc 是实例级「开户规则」脚本必须导出的函数名。
	RequestFunc  = "build"
	ResponseFunc = "handle"
	AccountFunc  = "account"

	scriptTimeout = time.Second
	maxCacheItems = 64
	maxBodyBytes  = 64 << 10
	maxTokenLen   = 4096
)

var (
	// ErrInvalid 表示脚本源码或产出不合法。
	ErrInvalid = errors.New("脚本不合法")

	allowedMethods = map[string]bool{
		http.MethodGet: true, http.MethodPost: true, http.MethodPut: true,
		http.MethodPatch: true, http.MethodDelete: true, http.MethodHead: true,
	}
	sensitiveKeys = map[string]bool{
		"token": true, "access_token": true, "jwt": true, "password": true,
		"secret": true, "credential": true, "credentials": true,
	}
	headerKeyPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

// RequestSpec 是 build(request, ctx) 的产出，Go 据此发起这一条接口的请求。
// BaseURL 可选：覆盖这一条接口的实际 host；留空表示沿用登记/实例的地址。
type RequestSpec struct {
	Token   string            `json:"token"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	BaseURL string            `json:"base_url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// Engine 缓存编译后的脚本；每次执行使用独立 VM，避免请求间状态串扰。
type Engine struct {
	mu       sync.Mutex
	programs map[string]*goja.Program
	order    []string
}

// NewEngine 构造脚本执行引擎。
func NewEngine() *Engine {
	return &Engine{programs: make(map[string]*goja.Program)}
}

// Validate 编译脚本并检查导出的函数名。源码为空表示「不使用脚本」，视为合法。
func (e *Engine) Validate(ctx context.Context, name, fnName, source string) error {
	if strings.TrimSpace(source) == "" {
		return nil
	}
	if len(source) > MaxSourceBytes {
		return fmt.Errorf("%w: 源码最多 %d 字节", ErrInvalid, MaxSourceBytes)
	}
	program, err := e.compile(name, source)
	if err != nil {
		return fmt.Errorf("%w: 编译失败: %v", ErrInvalid, err)
	}
	return execute(ctx, program, func(vm *goja.Runtime) error {
		if _, ok := goja.AssertFunction(vm.Get(fnName)); !ok {
			return fmt.Errorf("%w: 缺少 %s() 函数", ErrInvalid, fnName)
		}
		return nil
	})
}

// Build 执行 build(request, ctx) 并校验产出的请求定义。
func (e *Engine) Build(ctx context.Context, name, source string, request, scriptCtx any) (RequestSpec, error) {
	exported, err := e.call(ctx, name, source, RequestFunc, request, scriptCtx)
	if err != nil {
		return RequestSpec{}, err
	}
	return decodeSpec(exported)
}

// Handle 执行 handle(response, ctx)，返回可直接放进响应里的 JSON 值。
func (e *Engine) Handle(ctx context.Context, name, source string, response, scriptCtx any) (any, error) {
	exported, err := e.call(ctx, name, source, ResponseFunc, response, scriptCtx)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(exported)
	if err != nil {
		return nil, fmt.Errorf("%w: handle 输出无法序列化: %v", ErrInvalid, err)
	}
	var value any
	if err := json.Unmarshal(encoded, &value); err != nil {
		return nil, fmt.Errorf("%w: handle 输出无法解析: %v", ErrInvalid, err)
	}
	return sanitizeValue(value, 0), nil
}

// Sanitize 按脚本产出的统一规则裁剪普通 JSON 值，供非脚本路径复用。
func (e *Engine) Sanitize(value any) any {
	return sanitizeValue(value, 0)
}

// Account 执行 account(ctx)，产出用户信息表。
// 与 Handle 共用同一套裁剪规则（深度/长度/键数上限、凭据键过滤），并要求结果必须是对象。
func (e *Engine) Account(ctx context.Context, name, source string, scriptCtx any) (map[string]any, error) {
	exported, err := e.call(ctx, name, source, AccountFunc, scriptCtx)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(exported)
	if err != nil {
		return nil, fmt.Errorf("%w: account 输出无法序列化: %v", ErrInvalid, err)
	}
	var value any
	if err := json.Unmarshal(encoded, &value); err != nil {
		return nil, fmt.Errorf("%w: account 输出无法解析: %v", ErrInvalid, err)
	}
	table, ok := sanitizeValue(value, 0).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: account 输出必须是对象", ErrInvalid)
	}
	return table, nil
}

func (e *Engine) call(ctx context.Context, name, source, fnName string, args ...any) (any, error) {
	program, err := e.compile(name, source)
	if err != nil {
		return nil, fmt.Errorf("脚本编译失败: %w", err)
	}
	var exported any
	err = execute(ctx, program, func(vm *goja.Runtime) error {
		fn, ok := goja.AssertFunction(vm.Get(fnName))
		if !ok {
			return fmt.Errorf("脚本缺少 %s 函数", fnName)
		}
		values := make([]goja.Value, 0, len(args))
		for _, arg := range args {
			values = append(values, vm.ToValue(arg))
		}
		result, err := fn(goja.Undefined(), values...)
		if err != nil {
			return err
		}
		exported = result.Export()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("脚本执行失败: %w", err)
	}
	return exported, nil
}

func execute(ctx context.Context, program *goja.Program, fn func(*goja.Runtime) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	done := make(chan struct{})
	timer := time.NewTimer(scriptTimeout)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-timer.C:
			vm.Interrupt(errors.New("脚本执行超时"))
		case <-done:
		}
	}()
	defer func() {
		close(done)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		vm.ClearInterrupt()
	}()
	if _, err := vm.RunProgram(program); err != nil {
		return err
	}
	return fn(vm)
}

func (e *Engine) compile(name, source string) (*goja.Program, error) {
	sum := sha256.Sum256([]byte(source))
	key := name + "\x00" + hex.EncodeToString(sum[:])
	e.mu.Lock()
	if program, ok := e.programs[key]; ok {
		e.mu.Unlock()
		return program, nil
	}
	e.mu.Unlock()

	program, err := goja.Compile(name, source, false)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if _, exists := e.programs[key]; !exists {
		e.programs[key] = program
		e.order = append(e.order, key)
		if len(e.order) > maxCacheItems {
			oldest := e.order[0]
			e.order = e.order[1:]
			delete(e.programs, oldest)
		}
	}
	cached := e.programs[key]
	e.mu.Unlock()
	return cached, nil
}

func decodeSpec(exported any) (RequestSpec, error) {
	encoded, err := json.Marshal(exported)
	if err != nil {
		return RequestSpec{}, fmt.Errorf("%w: build 输出无法序列化: %v", ErrInvalid, err)
	}
	var raw RequestSpec
	if err := json.Unmarshal(encoded, &raw); err != nil {
		return RequestSpec{}, fmt.Errorf("%w: build 输出字段类型错误: %v", ErrInvalid, err)
	}
	raw.Method = strings.ToUpper(strings.TrimSpace(raw.Method))
	if raw.Method == "" {
		raw.Method = http.MethodGet
	}
	if !allowedMethods[raw.Method] {
		return RequestSpec{}, fmt.Errorf("%w: 不支持的请求方法 %q", ErrInvalid, raw.Method)
	}
	raw.Path = strings.TrimSpace(raw.Path)
	if !strings.HasPrefix(raw.Path, "/") || strings.Contains(raw.Path, "://") || hasDotDotSegment(raw.Path) {
		return RequestSpec{}, fmt.Errorf("%w: path 必须是以 / 开头的相对路径", ErrInvalid)
	}
	raw.BaseURL = strings.TrimSpace(raw.BaseURL)
	if raw.BaseURL != "" {
		parsed, err := url.Parse(raw.BaseURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return RequestSpec{}, fmt.Errorf("%w: base_url 必须是合法的 http/https 主机地址", ErrInvalid)
		}
		raw.BaseURL = strings.TrimRight(parsed.String(), "/")
	}
	if len(raw.Token) > maxTokenLen {
		return RequestSpec{}, fmt.Errorf("%w: token 过长", ErrInvalid)
	}
	if len(raw.Body) > maxBodyBytes {
		return RequestSpec{}, fmt.Errorf("%w: body 最多 64 KiB", ErrInvalid)
	}
	if len(raw.Headers) > 16 {
		return RequestSpec{}, fmt.Errorf("%w: headers 最多 16 项", ErrInvalid)
	}
	headers := make(map[string]string, len(raw.Headers))
	for key, value := range raw.Headers {
		key = strings.TrimSpace(key)
		if !headerKeyPattern.MatchString(key) || len(value) > 4096 || strings.ContainsAny(value, "\r\n") {
			return RequestSpec{}, fmt.Errorf("%w: headers 字段非法", ErrInvalid)
		}
		headers[key] = value
	}
	raw.Headers = headers
	return raw, nil
}

func hasDotDotSegment(path string) bool {
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

// sanitizeValue 把脚本产出限制成可安全返回给宿主的 JSON 值，并丢掉凭据类字段。
func sanitizeValue(value any, depth int) any {
	if depth > 6 || value == nil {
		return nil
	}
	switch typed := value.(type) {
	case bool, float64:
		return typed
	case string:
		if len(typed) > maxTokenLen {
			return typed[:maxTokenLen]
		}
		return typed
	case []any:
		if len(typed) > 256 {
			typed = typed[:256]
		}
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, sanitizeValue(item, depth+1))
		}
		return out
	case map[string]any:
		if len(typed) > 64 {
			return nil
		}
		out := make(map[string]any, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if sensitiveKeys[strings.ToLower(strings.TrimSpace(key))] {
				continue
			}
			out[key] = sanitizeValue(typed[key], depth+1)
		}
		return out
	default:
		return nil
	}
}
