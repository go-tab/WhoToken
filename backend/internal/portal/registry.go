package portal

import (
	"sort"
	"sync"
)

// 门户插件注册表（注册制，与 database/sql 驱动注册同款模式）。
//
// 新增门户类型 = 在本目录新增一个 <kind>.go 文件，实现 Provider 并在 init() 注册，
// 不需要改动任何既有文件；配置侧 kind 合法性由注册表动态校验。
var (
	providersMu sync.RWMutex
	providers   = map[string]Provider{}
)

func registerProvider(kind string, p Provider) {
	providersMu.Lock()
	defer providersMu.Unlock()
	if kind == "" || p == nil {
		panic("portal: 注册插件的 kind/provider 不能为空")
	}
	if _, dup := providers[kind]; dup {
		panic("portal: 门户插件 kind 重复注册: " + kind)
	}
	providers[kind] = p
}

func providerFor(kind string) (Provider, bool) {
	providersMu.RLock()
	defer providersMu.RUnlock()
	p, ok := providers[kind]
	return p, ok
}

func providerKinds() []string {
	providersMu.RLock()
	defer providersMu.RUnlock()
	out := make([]string, 0, len(providers))
	for k := range providers {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
