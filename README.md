# WhoToken

> go-tab 产品线下的独立开源专项：**外部门户令牌验真工具 + web 调试台**。
> 一个 Go module、一个独立 HTTP 服务；验真逻辑在宿主进程之外，宿主只消费公开 client 包。

模块路径：`github.com/go-tab/whotoken` · 仓库：`github.com/go-tab/WhoToken` · 许可证：GPL-3.0（与 go-tab 一致）

当前工作区代码是**内部工具模式**，尚未打新 tag。已发布的 `v0.1.1` 仍带自身 Bearer 鉴权；本目录下的改动落地并发布后才以本文为准。

## 它解决什么问题

宿主（例如 go-table1）在 iframe 嵌入场景里拿到外部门户带出的令牌，但**令牌的真伪只能由门户自己判定**。WhoToken 把这件事外包成独立进程：

- 宿主只发一个「门户名 + 令牌」，拿回归一身份；
- 门户地址、验真路径、插件类型全部由 WhoToken 侧配置驱动；
- 自带 web 调试台：配置清单进入单实例详情页，管理该实例的多条外部接口（验真、身份、组织），查看请求预览、处理流程并粘贴令牌验证；
- 拿到的身份由宿主自己投影成页面变量，WhoToken 不做用户映射、不做权限映射。

**边界**：WhoToken 默认只监听回环地址，不对公网开放。当前阶段不启用自身鉴权；如果以后做企业级共享服务，再把鉴权作为独立阶段加回来。

## 对外契约

宿主通过**发布版本**单向消费，不引用本仓源码：

1. **Go module**：`go get github.com/go-tab/whotoken@<版本>`，公开包 `client`。
2. **HTTP API**：见 [`docs/contract.md`](docs/contract.md)（含单实例接口列表与调试调用）。
3. **Web 调试台**：服务路径 `/whotoken/` 提供静态单页。

契约变更先在 `docs/contract.md` 定稿并发版，再被宿主升级消费。

## 目录结构

| 路径 | 作用 |
| --- | --- |
| `client/` | 公开 Go 客户端与归一身份类型（仓库根，import 路径稳定） |
| `backend/cmd/whotokend/` | 独立验真工具二进制 |
| `backend/internal/portal/` | 插件注册表、YAML/SQLite 配置合并、接口登记与调试调用、验真归一 |
| `backend/internal/httpapi/` | `/healthz`、`/v1/portals`、`/v1/introspect` 与配置 CRUD |
| `backend/internal/web/static/` | 前端构建产物落点（`go:embed`），只保留 `.gitkeep` 进版本库 |
| `backend/config/portals.d/` | 默认配置目录（YAML demo，页面只读） |
| `backend/data/whotoken.db` | 自定义配置库（gitignore，运行时自动创建） |
| `frontend/` | pnpm + React + Vite 调试台源码 |
| `scripts/start.sh` | 部署包启动脚本 |
| `docs/contract.md` | HTTP 契约真源 |
| `docs/design-direction.md` | 工具化配置方向稿 |

## 本地开发

后端热重载（默认 `127.0.0.1:19080`）：

```bash
make air
```

前端调试台（`127.0.0.1:15180`，基座 `/whotoken/`，`/v1` 代理到后端）：

```bash
make dev
```

打开 `http://127.0.0.1:15180/whotoken/` 进入**配置清单**，页面自动载入配置，不需要填服务 token：

- 「新增」创建实例；点击实例名或「进入详情」打开该实例的独立详情页 `/whotoken/portals/<name>`；
- 「默认」是随仓库自带的配置（只读），「自定义」是页面「新增」创建的配置（可编辑、删除）；
- 详情页可直接刷新、分享、浏览器前进/后退，静态服务会把该路径兜底到单页入口。

单实例详情页左侧是**接口列表**，可「新增」验真、身份、组织等外部接口；右侧是选中接口的编辑表单、请求预览、令牌输入与解析结果。首次进入会按实例的验真配置生成一条起始接口，之后可自由增删改。

未安装 `air` 时 `make air` 自动回退 `go run`。

## 配置来源（实现说明）

页面统一用「默认」/「自定义」区分配置；使用者不需要关心底层是 YAML 还是 SQLite。以下为实现说明。

单实例详情页里的接口列表是管理后台新增的数据，统一存在 `WHOTOKEN_DB` 指向的配置库中（`portal_apis` 表）；实例配置本身仍按上述双来源合并。接口只用于管理、请求预览与调试调用，不改变 `/v1/introspect` 的验真行为。

### 默认配置（YAML demo）

`backend/config/portals.d/*.yaml` 是默认底座，保证仓库检出后单独能跑起来。页面只读，不覆盖 YAML 文件。

### 自定义配置（SQLite）

默认路径：

```text
backend/data/whotoken.db
```

可用 `WHOTOKEN_DB` 覆盖。数据库表在首次启动时自动创建。页面里的新增、编辑、删除、启停只作用于自定义配置。

### 实例命名与分类

- `name` 是**具体实例名**，建议写成「平台族 + 版本 + 特殊配置」，例如 `jeecg-3.8.3-dataportal`、`jeecg-3.8.3-sb2`、`ruoyi-3.9.2-getinfo`；
- `category` 是**产品分类标签**，例如 `jeecgboot`、`ruoyi`，用于左侧分组和配置清单标签；
- `kind` 是插件类型，例如 `jeecg`、`ruoyi`；
- 一个实例名只对应一条生效配置，不再把「demo 同名配置」和「本地启用同名配置」重复列出来。

### 合并规则

- 默认配置先加载（YAML），自定义配置后加载（SQLite）；
- 同名默认配置由后加载文件覆盖前加载文件（`*.local.yaml` 通常覆盖 `example.yaml`）；
- `name` 是运行时路由键；
- 同名自定义配置最终覆盖默认配置，并标记 `source=sqlite`；
- `GET /v1/portals` 返回技术取值 `yaml`/`sqlite`，页面则显示「默认」/「自定义」；
- 两者都显示 `name`、`display_name`、`category`、`kind`、`source`。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `WHOTOKEN_LISTEN` | `127.0.0.1:19080` | 服务监听地址，默认只监听回环 |
| `WHOTOKEN_CONFIG` | `$(CURDIR)/backend/config/portals.d` | 默认配置目录（YAML） |
| `WHOTOKEN_DB` | `$(CURDIR)/backend/data/whotoken.db` | 自定义配置库路径（SQLite） |
| `WHOTOKEN_WEB_DIR` | 空 | 部署包静态页目录；为空时回退内嵌资源 |

`WHOTOKEN_TOKEN` 已不再使用。

## 构建与部署

单二进制构建：

```bash
make build
WHOTOKEN_CONFIG=$(pwd)/backend/config/portals.d \
WHOTOKEN_DB=$(pwd)/backend/data/whotoken.db \
./whotokend
curl -s http://127.0.0.1:19080/healthz
```

部署包：

```bash
make package
# 产物：dist/output/whotoken-<version>-<platform>.tar.gz
```

包内结构：

```text
whotoken/
├── bin/whotokend
├── web/
├── config/portals.d/
├── data/
├── start.sh
└── LICENSE
```

解包启动：

```bash
tar -xzf dist/output/whotoken-<version>-<platform>.tar.gz
cd whotoken
./start.sh
curl -s http://127.0.0.1:19080/whotoken/
```

`start.sh` 自动绑定包内 `web/`、`config/portals.d/`、`data/whotoken.db`。`/whotoken/`、`/whotoken/portals/<name>` 与 `/v1/*` 都由同一个 `whotokend` 提供，详情页路径回退到单页入口，不需要 nginx。交叉编译可用 `GOOS=linux GOARCH=amd64 make package`。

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
	c := &client.Client{BaseURL: "http://127.0.0.1:19080"}
	identity, err := c.Introspect(context.Background(), "jeecg-3.8.3-dataportal", " jwt.token.here ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("valid=%t user=%s org=%s roles=%v\n", identity.Valid, identity.Username, identity.OrgCode, identity.Roles)
}
```

`client.Token` 是历史兼容字段，当前内部工具模式不再发送。

## 校验

```bash
make check   # go vet + go test + 前端 type-check
```
