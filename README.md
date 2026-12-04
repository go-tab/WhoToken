# WhoToken

> go-tab 产品线下的独立开源专项：**外部门户令牌验真服务 + web 调试台**。
> 一个 Go module、一个独立 HTTP 服务；验真逻辑在宿主进程之外，宿主只消费公开 client 包。

模块路径：`github.com/go-tab/whotoken` · 仓库：`github.com/go-tab/WhoToken` · 许可证：GPL-3.0（与 go-tab 一致）

## 它解决什么问题

宿主（例如报表平台）在 iframe 嵌入场景里拿到外部门户带出的令牌，但**令牌的真伪只能由门户自己判定**——门户持有签名密钥与在线态。WhoToken 把这件事外包成独立进程：

- 宿主只发一个「门户名 + 令牌」给 WhoToken，拿回归一化的身份（用户名、组织、部门、角色）；
- 门户地址、验真路径、插件类型全部由 WhoToken 侧配置驱动，宿主不认识任何具体门户产品；
- 自带 web 调试台，可直接粘贴令牌查看验真效果，不必在宿主里埋调试入口。

**边界**：WhoToken 只回答「这个令牌是谁」，不签发宿主会话、不建宿主账号、不做宿主权限映射；这些业务语义留在宿主。服务默认只监听回环地址，不对公网开放。

## 对外契约

对外只发三样东西，宿主通过**发布版本**单向消费，不引用本仓源码：

1. **Go module**：`go get github.com/go-tab/whotoken@<版本>`，公开包 `client`（HTTP 客户端、请求/响应类型）。
2. **HTTP API**：`GET /healthz`、`GET /v1/portals`、`POST /v1/introspect`，见 [`docs/contract.md`](docs/contract.md)。
3. **Web 调试台**：服务根路径 `/` 提供静态单页，仅供本地调试。

契约变更先在 `docs/contract.md` 定稿并发版，再被宿主升级消费。

## 组成

| 路径 | 作用 |
| --- | --- |
| `client/` | 公开 exports：纯 Go HTTP 客户端与归一身份类型 |
| `internal/portal/` | 门户插件注册表、配置加载、验真归一（jeecg / ruoyi 等） |
| `internal/httpapi/` | `/healthz`、`/v1/portals`、`/v1/introspect`，Bearer token fail-closed |
| `cmd/whotokend/` | 独立验真服务二进制，内嵌 web 调试台 |
| `internal/web/static/` | 调试台静态资源（`go:embed`，无前端构建链） |
| `config/portals.d/` | 门户接线配置样例（drop-in，每个文件一份） |
| `docs/contract.md` | HTTP 契约真源 |

## 安装与启动

宿主侧：

```bash
go get github.com/go-tab/whotoken@latest
```

验真服务本体（纯 Go，`CGO_ENABLED=0`）：

```bash
make build
WHOTOKEN_LISTEN=127.0.0.1:19080 \
WHOTOKEN_CONFIG=./config/portals.d \
WHOTOKEN_TOKEN=change-me \
./whotokend
```

健康检查与调试台：

```bash
curl -s http://127.0.0.1:19080/healthz
open http://127.0.0.1:19080/
```

## Go module 用法

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/go-tab/whotoken/client"
)

func main() {
	c := &client.Client{
		BaseURL: "http://127.0.0.1:19080",
		Token:   "change-me",
	}
	identity, err := c.Introspect(context.Background(), "jeecgboot", " jwt.token.here ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("valid=%t user=%s org=%s roles=%v\n", identity.Valid, identity.Username, identity.OrgCode, identity.Roles)
}
```

## 配置

`config/portals.d/*.yaml`，每个文件是一份独立配置：

```yaml
portals:
  - name: example
    enabled: true
    kind: jeecg
    base_url: http://127.0.0.1:8080/jeecg-boot
    introspect_path: /sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}
    third_type: dataportal
    tenant_id: "0"
    timeout_ms: 5000
```

新增门户类型 = 在 `internal/portal/` 新增一个 `<kind>.go`，实现 `Provider` 并调用 `registerProvider`，公共文件零改动。

## 校验

```bash
make check
```
