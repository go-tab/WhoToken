# WhoToken

> go-tab 产品线下的独立开源专项：**外部门户令牌验真服务 + web 调试台**。
> 一个 Go module、一个独立 HTTP 服务；验真逻辑在宿主进程之外，宿主只消费公开 client 包。

模块路径：`github.com/go-tab/whotoken` · 仓库：`github.com/go-tab/WhoToken` · 许可证：GPL-3.0（与 go-tab 一致）

## 它解决什么问题

宿主（例如报表平台）在 iframe 嵌入场景里拿到外部门户带出的令牌，但**令牌的真伪只能由门户自己判定**——门户持有签名密钥与在线态。WhoToken 把这件事外包成独立进程：

- 宿主只发一个「门户名 + 令牌」给 WhoToken，拿回归一化的身份（用户名、组织、部门、角色）；
- 门户地址、验真路径、插件类型全部由 WhoToken 侧配置驱动，宿主不认识任何具体门户产品；
- 自带 pnpm + React 的 web 调试台，可直接粘贴令牌查看验真效果，不必在宿主里埋调试入口。

**边界**：WhoToken 只回答「这个令牌是谁」，不签发宿主会话、不建宿主账号、不做宿主权限映射；这些业务语义留在宿主。服务默认只监听回环地址，不对公网开放。

## 对外契约

对外只发三样东西，宿主通过**发布版本**单向消费，不引用本仓源码：

1. **Go module**：`go get github.com/go-tab/whotoken@<版本>`，公开包 `client`（HTTP 客户端、请求/响应类型）。
2. **HTTP API**：`GET /healthz`、`GET /v1/portals`、`POST /v1/introspect`，见 [`docs/contract.md`](docs/contract.md)。
3. **Web 调试台**：服务路径 `/whotoken/` 提供静态单页，仅供本地调试。

契约变更先在 `docs/contract.md` 定稿并发版，再被宿主升级消费。

## 目录结构

| 路径 | 作用 |
| --- | --- |
| `client/` | 公开 exports：纯 Go HTTP 客户端与归一身份类型（仓库根，import 路径稳定） |
| `backend/cmd/whotokend/` | 独立验真服务二进制，内嵌 web 调试台 |
| `backend/internal/portal/` | 门户插件注册表、配置加载、验真归一（jeecg / ruoyi 等） |
| `backend/internal/httpapi/` | `/healthz`、`/v1/portals`、`/v1/introspect`，Bearer token fail-closed |
| `backend/internal/web/static/` | 前端构建产物落点（`go:embed`），只保留 `.gitkeep` 进版本库 |
| `backend/config/portals.d/` | 门户接线配置样例（drop-in，每个文件一份） |
| `frontend/` | pnpm + React + Vite 调试台源码（标准独立 web 服务） |
| `scripts/start.sh` | 部署包启动脚本：绑定包内 web/config 路径后启动服务 |
| `dist/output/` | `make package` 产出的部署压缩包（gitignore） |
| `docs/contract.md` | HTTP 契约真源 |

## 本地开发

后端热重载（默认 `127.0.0.1:19080`，开发 token `dev-token`）：

```bash
make air
```

前端调试台（pnpm + React dev server，`:15180`，基座 `/whotoken/`，`/v1` 代理到后端）：

```bash
make dev
```

打开 `http://127.0.0.1:15180/whotoken/`，填入服务 token `dev-token` 并载入门户配置。调试台左侧按平台名列出菜单，一个平台一个；右侧显示该平台从后台配置推导出的服务地址、请求预览（JWT 打码）以及按 `kind` 区分的处理流程，最后粘贴 `jeecgtoken` 即可解析。两个命令分别在两个终端运行；未安装 `air` 时 `make air` 自动回退 `go run`。

单二进制构建（先构建前端再编译后端，调试台内嵌进二进制）：

```bash
make build
WHOTOKEN_CONFIG=$(pwd)/backend/config/portals.d \
WHOTOKEN_TOKEN=change-me \
./whotokend
curl -s http://127.0.0.1:19080/healthz
```

### 部署包：解压即用，无需 nginx

```bash
make package
# 产物：dist/output/whotoken-<version>-<platform>.tar.gz
```

包内结构固定：

```text
whotoken/
├── bin/whotokend
├── web/                 # 前端静态页，由 whotoken 直接提供
├── config/portals.d/    # 门户配置样例，按需改成自己的 *.yaml
├── start.sh
└── LICENSE
```

解包并启动：

```bash
tar -xzf dist/output/whotoken-<version>-<platform>.tar.gz
cd whotoken
WHOTOKEN_TOKEN=change-me ./start.sh
curl -s http://127.0.0.1:19080/whotoken/
curl -s http://127.0.0.1:19080/healthz
```

`start.sh` 自动把 `WHOTOKEN_WEB_DIR` 指向包内 `web/`、把 `WHOTOKEN_CONFIG` 指向包内 `config/portals.d/`，默认监听 `127.0.0.1:19080`；可用 `WHOTOKEN_LISTEN` 覆盖。`WHOTOKEN_TOKEN` 必须显式设置，否则拒绝启动。`/whotoken/` 与 `/v1/*` 都由同一个 `whotokend` 提供，不需要再装 nginx；`/` 会 302 到 `/whotoken/`。

默认包只带配置样例（门户全部禁用）。部署时编辑 `config/portals.d/*.yaml` 并重启；`*.local.yaml` 不会进入部署包。需要交叉编译时设置 `GOOS`/`GOARCH`，例如 `GOOS=linux GOARCH=amd64 make package`。

宿主侧只需：

```bash
go get github.com/go-tab/whotoken@latest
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

`backend/config/portals.d/*.yaml`，每个文件是一份独立配置：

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

新增门户类型 = 在 `backend/internal/portal/` 新增一个 `<kind>.go`，实现 `Provider` 并调用 `registerProvider`，公共文件零改动。

## 校验

```bash
make check   # go vet + go test + 前端 type-check
```
