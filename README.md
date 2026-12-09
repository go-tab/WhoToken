# WhoToken

> go-tab 产品线下的独立开源专项：**外部门户令牌验真工具 + web 调试台**。
> 一个 Go module、一个独立 HTTP 服务；验真逻辑在宿主进程之外，宿主只消费公开 client 包。

模块路径：`github.com/go-tab/whotoken` · 仓库：`github.com/go-tab/WhoToken` · 许可证：GPL-3.0（与 go-tab 一致）

当前工作区（未发布）已启用**权限模式**：管理员可管理账户，配置写操作需要登录；调试台 Web 默认经登录页自动填入并提交 `admin` / `admin9986`，配置 `WHOTOKEN_WEB_LOGIN_REQUIRED=1` 后必须浏览器手工登录；宿主验真链路保持无鉴权。契约以本文与 [`docs/contract.md`](docs/contract.md) 为准；已发布的 `v0.1.2` 为内部工具模式（不启用自身鉴权），更早的 `v0.1.1` 带自身 Bearer 鉴权。

## 它解决什么问题

宿主（例如 go-table1）在 iframe 嵌入场景里拿到外部门户带出的令牌，但**令牌的真伪只能由门户自己判定**。WhoToken 把这件事外包成独立进程：

- A（页面嵌入方）在 URL 上写死 `portal=<实例名>`，并按约定带出令牌参数（如 `jeecgtoken=<JWT>`）；
- B（go-table1）系统总体只配一个 WhoToken 服务地址，把收到的请求镜像原样转发给 C，不认识门户语义；
- C（WhoToken）按 `portal` 直接命中实例，**按接口顺序逐条请求一遍**，把结果列表整理后直接返回 B，B 放进页面变量池；
- 每条接口有「请求脚本 `build`」与「结果脚本 `handle`」两个动态环节，脚本留空就按登记的静态配置发请求并原样返回；
- 没有 plan 路由分析、catalog 与全局规则；实例在请求到达时就已经确定。

**边界**：WhoToken 默认只监听回环地址，不对公网开放。调试台默认经登录页自动填入并提交 `admin` / `admin9986`；把 `WHOTOKEN_WEB_LOGIN_REQUIRED=1` 写进配置文件后改为强制浏览器手工登录。宿主验真接口仍无需鉴权。

## 用户信息表与账号对接方式

每个实例可以在实例配置页选「账号对接方式」：`none`（默认，只验真、不生成用户信息表）、`mapped`（按字段对照表生成）、`rule`（按开户规则脚本生成）。

宿主在聚合请求里只标注「这次要不要建号」；本服务按实例上用户自己配的规则，输出一张符合宿主组织架构格式的**用户信息表**。
字段名、层级与取值口径都由配置决定，服务不规定必须叫什么，也不判断这个人该有什么权限。
开户规则是一段纯计算的 `account(ctx)` 脚本，与接口级两段脚本共用同一套受限执行环境、编译校验与调试台编辑器；
接新的第三方平台只加实例配置和规则，不改宿主代码。不传场景标注时，响应只多出一个可忽略的 `user_table.status="skipped"`，老宿主行为不变。

字段、请求标注与响应形状见 [`docs/contract.md`](docs/contract.md) 的「用户信息表与开户规则」。

## 对外契约

宿主通过**发布版本**单向消费，不引用本仓源码：

1. **Go module**：`go get github.com/go-tab/whotoken@<版本>`，公开包 `client`。
2. **HTTP API**：见 [`docs/contract.md`](docs/contract.md)（含单实例接口列表、`POST /whotoken/v1/aggregate` 顺序聚合、两段接口脚本、`POST /whotoken/v1/scripts/validate` 与单接口调试）。
3. **Web 调试台**：`/whotoken/` 提供配置清单；每个实例下拆成三个独立页面 —— `/whotoken/portals/<name>`（实例配置）、`/apis`（接口配置）、`/debug`（调试台，内部按内容分 tab）。

契约变更先在 `docs/contract.md` 定稿并发版，再被宿主升级消费。

## 目录结构

| 路径 | 作用 |
| --- | --- |
| `client/` | 公开 Go 客户端与归一身份类型（仓库根，import 路径稳定） |
| `backend/cmd/whotokend/` | 独立验真工具二进制 |
| `backend/internal/portal/` | 插件注册表、YAML/SQLite 配置合并、接口登记与模板、接口调用与验真归一 |
| `backend/internal/httpapi/` | `/whotoken/healthz`、`/whotoken/v1/portals`、`/whotoken/v1/introspect`、`/whotoken/v1/aggregate`、`/whotoken/v1/scripts/validate` 与接口 CRUD |
| `backend/internal/scripts/` | 接口级两段脚本的 goja 编译缓存、受限执行与输出校验 |
| `backend/internal/web/static/` | 前端构建产物落点（`go:embed`），只保留 `.gitkeep` 进版本库 |
| `backend/config/portals.d/` | 默认配置目录（YAML demo，页面只读） |
| `backend/data/whotoken.db` | 自定义实例与接口/脚本登记库（gitignore，运行时自动创建） |
| `frontend/` | pnpm + React + Vite 调试台源码 |
| `config/environment` | **环境选择文件**：只改这里的 `WHOTOKEN_ENV` 就切换整套端口 |
| `config/environments/whotoken.*.conf` | 每套环境一份变量文件（后端端口、调试台端口、监听地址） |
| `scripts/start.sh` | 部署包启动脚本 |
| `docs/contract.md` | HTTP 契约真源 |
| `docs/design-direction.md` | 工具化配置与简化方向稿 |
| `docs/portal-apis-jeecgboot-sb2.md` | JeecgBoot 3.8.3（Shiro 版）外部接口登记清单与验真边界 |

## 本地开发

### 环境切换（端口唯一真源）

后续要换端口或换环境，**只改 `config/environment` 这一行**：

```text
WHOTOKEN_ENV=local
```

`config/environments/` 下每个 `whotoken.<名字>.conf` 对应一套环境，`<名字>` 就是可选值：

| 环境 | 文件 | 说明 |
| --- | --- | --- |
| `local` | `whotoken.local.conf` | 本地默认，端口 9009 |
| `dev` | `whotoken.dev.conf` | 联调，另一套端口，可与 local 同时启动 |
| `test` | `whotoken.test.conf` | 测试/回归，另一套端口 |

改完后**重启** `make air` / `make dev`：后端监听地址、Vite 调试台端口、`/whotoken/v1` 与 `/whotoken/healthz` 的代理目标会一起切换。`Makefile` 与 `frontend/vite.config.ts` 读的是同一份文件；部署包运行期只读 `whotoken.conf`。

- 查看当前生效配置：`make env`；
- 临时覆盖：`make air WHOTOKEN_PORT=9090` 或 `WHOTOKEN_PORT=9090 pnpm dev`，同名 shell 环境变量优先于文件；
- 新增环境：复制 `config/environments/whotoken.local.conf` 为 `whotoken.<名字>.conf`，改里面三项值，再把 `config/environment` 的 `WHOTOKEN_ENV` 写成该名字；
- 环境文件是纯 `KEY=VALUE`，`#` 开头为注释，值后不要写行内注释；`WHOTOKEN_HOST` 建议保持 `127.0.0.1`，服务不对公网开放。

后端热重载（监听地址取所选环境文件）：

```bash
make air
```

前端调试台（端口取所选环境文件的 `WHOTOKEN_WEB_PORT`，基座 `/whotoken/`，`/v1` 代理到同环境后端）：

```bash
make dev
```

打开 `http://<WHOTOKEN_HOST>:<WHOTOKEN_WEB_PORT>/whotoken/` 进入**配置清单**（默认环境的具体值见 `config/environments/whotoken.local.conf`），页面自动载入配置，不需要填服务 token：

调试台已启用权限模式：首次启动自动创建管理员 `admin` / `admin9986`，登录态用 HttpOnly cookie 保存 12 小时。默认 `WHOTOKEN_WEB_LOGIN_REQUIRED=0`，未登录访问统一跳转 `/whotoken/login`，登录页自动填入并提交 `admin` / `admin9986`，成功后进入配置清单（不需要手工输入）；改成 `1` 后同样跳转登录页，但必须手工填写。登录页始终提供手工入口：自动登录模式下可点「使用其他账号登录」切入手工填写，也可在左侧导航点「退出登录 / 切换账号」退出；退出后本次浏览器会话保持手工登录，不会再次自动提交，登录页可点「恢复自动登录」回到默认账户。自动登录只作用于 Web 页面，裸 API 调用仍需登录；宿主验真接口 `/whotoken/v1/introspect`、`/aggregate` 和只读配置清单 `/whotoken/v1/portals` 始终不需要登录。管理员在「用户管理」可新增账户、重置密码、调整角色（管理员 / 普通用户）与启停账户，系统始终保留至少一个启用的管理员。

- 「新增」创建实例；点击实例名或「进入详情」打开该实例的**实例配置页**；页面顶部页签可切换到另外两个独立页面；
- 「默认」是随仓库自带的 YAML 配置（文件只读），「自定义」是页面「新增」创建的配置（可编辑、删除）；编辑默认实例会生成同名自定义覆盖配置，或改名另存为新实例，YAML 文件不变；
- 实例与接口标识都可以改名：自定义实例改名时其接口登记一并迁移，接口改名后地址栏 `?api=` 同步更新；实例与接口均支持增删改查；
- 每个实例拆成**三个独立详情页**，配置与调试互不混放：

  | 页面 | 路径 | 内容 |
  | --- | --- | --- |
  | 实例配置 | `/whotoken/portals/<name>`（也可写 `/instance`） | 实例全部字段（显示名、分类、处理方式、`base_url` / host、验真路径、令牌解析来源、超时、扩展字段、启用状态）、保存 / 还原与只读摘要 |
  | 接口配置 | `/whotoken/portals/<name>/apis?api=<接口标识>` | 接口列表、右键 / `⋯` 全字段修改、对标与实际双层编辑、两段脚本编辑器、模板套用与请求预览 |
  | 调试台 | `/whotoken/portals/<name>/debug?tab=<tab>` | 只放调用与结果，分「顺序调用 / 单接口调试 / 请求预览 / 接入约定」四个 tab；填令牌时实时显示真实请求地址，返回结果再按「返回内容 / 返回头 / 请求信息 / 请求头」分 tab |

- host 就改在实例配置页的 `base_url` 输入框（右键该页卡片也能直达）；接口配置页可逐条用 `base_url` 覆盖 host；
- 接口是双层定义：`reference_path` 是模板「对标接口」（功能点基线），`base_url` + `path` 是运行时「实际接口」（含 host）。默认「对标接口模式」跟随对标路径与实例 host；现场改了 API 名称或换了主机时切到「自定义实际地址」；
- 接口配置页里**每一条接口**都能直接改：右键接口（或点右侧 `⋯`）打开菜单，可改基础配置、两段脚本、启停、恢复对标接口模式、跳到调试台跑这条接口与删除；接口编辑器常驻，不再需要展开折叠面板；
- 调试台的 tab 用 `?tab=` 记住，刷新与分享都落在同一 tab；从接口配置页点「在调试台跑这条接口」会带 `?api=` 跳到单接口调试 tab 并选中该接口；
- 静态服务对 `/whotoken/portals/*` 兜底到单页入口，三个页面都能刷新、分享、浏览器前进/后退；旧链接 `/whotoken/portals/<name>?api=xxx` 自动规范到接口配置页路径并保留选中接口；
- 全站左侧导航常驻，可直接返回配置清单或跳转任意实例，页面内不必各自做返回。

**实例配置页**只有实例表单与只读摘要，不含接口列表与调用结果。**接口配置页**左侧接口列表带顺序号、双层接口地址（对标 / 实际）与两段脚本标记；「套用默认模板」按 `kind` 重建默认接口列表。右侧编辑器分三栏：「基础配置 / 对标与实际接口」「① 请求脚本 build」「② 结果脚本 handle」，可在线校验、保存。基础配置里可选「对标接口模式」（默认）或「自定义实际地址」，后者可单独改实际路径与 host；完整实际地址实时预览。脚本保存时服务端会先编译校验，下一次请求即生效，无需重启。

**调试台**按内容分四个 tab：「顺序调用」填令牌即可，C 按 `portal` 直接命中实例，按 `sort_order` 逐条请求启用的接口，把 `identity` 与 `apis` 结果列表返回给 B 预览；「单接口调试」只跑选中一条；「请求预览」只读查看登记配置与执行顺序；「接入约定」展示 A → B → C 链路、示例 URL 与两段脚本契约。

填入令牌时，「顺序调用」会列出本次会请求的每条启用接口的**真实地址**并展开请求头与请求体（不少接口把令牌放在 `X-Access-Token` 这类请求头里），「单接口调试」则只展开选中那一条；都随输入逐个字变化，不用等请求发出才知道打到了哪里（默认显示真实令牌，可一键切回 `<JWT>` 打码视图；明文只在本机浏览器显示，C 的日志与响应始终打码）。请求返回后，单接口结果与顺序调用里的**每一条**接口结果都按「返回内容（第一个 tab）/ 返回头 / 请求信息 / 请求头」分开展示：返回内容看 `output` 与原始响应，返回头看上游响应头，请求信息看方法、完整地址、请求体、状态耗时与请求预览，请求头看实际发出的请求头。若接口配了请求脚本并在运行期改写了请求内容，实时地址只是登记配置的预拼，实际发出的请求以返回结果的「请求信息」「请求头」为准。

未安装 `air` 时 `make air` 自动回退 `go run`。切换环境后需重启（air 不监听 `.conf` 变化）；`make env` 可随时确认当前生效的端口。

## 配置来源（实现说明）

页面统一用「默认」/「自定义」区分配置；使用者不需要关心底层是 YAML 还是 SQLite。以下为实现说明。

接口配置页里的接口列表与两段脚本源码统一存在 `WHOTOKEN_DB` 指向的配置库中（`portal_apis` 表，含 `targets`、`reference_path`、`base_url`、`request_script`、`response_script`）。实例配置本身仍按上述双来源合并；令牌来自实例的 `token_sources`，第一个 `query:` 项的参数名就是 A 用的约定参数名。接口用于管理、请求预览、单接口调试与 `/whotoken/v1/aggregate` 顺序执行，不改变 `/whotoken/v1/introspect` 的验真行为。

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
- `GET /whotoken/v1/portals` 返回技术取值 `yaml`/`sqlite`，页面则显示「默认」/「自定义」；
- 两者都显示 `name`、`display_name`、`category`、`kind`、`source`。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `WHOTOKEN_ENV` | `local` | 当前环境名，来自 `config/environment` |
| `WHOTOKEN_HOST` | 环境文件 | 监听地址，保持回环、不对公网开放 |
| `WHOTOKEN_PORT` | 环境文件 | 后端端口 |
| `WHOTOKEN_WEB_PORT` | 环境文件 | Vite 调试台端口 |
| `WHOTOKEN_WEB_LOGIN_REQUIRED` | `0` | `1` / `true` / `yes` / `on` 强制浏览器登录；默认 `0` 由登录页自动填入并提交 `admin` / `admin9986` |
| `WHOTOKEN_LISTEN` | `<HOST>:<PORT>` | 服务监听地址，由 `Makefile` / `start.sh` 注入；直接覆盖它可临时改地址 |
| `WHOTOKEN_CONFIG` | `$(CURDIR)/backend/config/portals.d` | 默认配置目录（YAML） |
| `WHOTOKEN_DB` | `$(CURDIR)/backend/data/whotoken.db` | 自定义配置库路径（SQLite） |
| `WHOTOKEN_WEB_DIR` | 空 | 部署包静态页目录；为空时回退内嵌资源 |
| `WHOTOKEN_LOG_RETENTION_DAYS` | `30` | 按天分片日志保留天数；空值、非法值或 `<=0` 都按 30 天处理 |
| `WHOTOKEN_DEBUG` | `0` | `1` / `true` / `yes` / `on` 打开结构化访问日志与成功链路日志；默认关闭，日志量不变 |

上述前五项由环境文件集中管理，一般不需要手工设置；命令行同名变量优先级最高。`WHOTOKEN_DEBUG` 默认 `0`，可用 `WHOTOKEN_DEBUG=1 make air` 或部署包 `WHOTOKEN_DEBUG=1 ./start.sh` 临时打开，不必改环境文件。`WHOTOKEN_WEB_LOGIN_REQUIRED` 同样写进所选环境文件或部署包 `whotoken.conf`，命令行可临时覆盖；默认 `0` 时由登录页自动提交，无需手工输入。`WHOTOKEN_TOKEN` 已不再使用。直接运行二进制且完全没有注入环境时，`whotokend` 回退到 `127.0.0.1:9009`（仅兜底，建议通过 `make` 或 `start.sh` 启动）。

## 日志与链路 ID

部署包的日志根目录固定为 `/data/logs/whotoken/`：`whotoken.conf` 只声明 `WHOTOKEN_LOG_DIR`，四类日志按天分片为 `server_YYYYMMDD.log` / `access_YYYYMMDD.log` / `error_YYYYMMDD.log` / `debug_YYYYMMDD.log`（需要拆开时可单独覆盖 `WHOTOKEN_SERVER_LOG` 等）。启动时和跨天切换文件时会清理超过 `WHOTOKEN_LOG_RETENTION_DAYS`（默认 30 天）的同类文件。`./sbin/server.sh start|stop|restart|status` 每次执行都会打印日志根目录、文件名规则和当天文件路径，以及 `tail` 查看命令；启动失败时还会附上当天 `server_YYYYMMDD.log` 最后 20 行。

C 接收两层可选请求头，**互不替代**：

| 层 | 请求头 | 合法值 | 说明 |
| --- | --- | --- | --- |
| 单请求 | `X-Request-Id` | `^[A-Za-z0-9_-]{8,64}$` | 与宿主中间件同口径；原样回写响应头，缺失/非法时本地生成 8 字节随机数的 hex |
| 分享会话 | `X-Gtab-Trace-Id` | `^[A-Za-z0-9_-]{8,128}$` | go-tab 产品线的会话级 ID；合法时原样回写，缺失/非法时不回写、不生成替代值 |

两个 ID 都会透传给上游门户接口，并写进打码后的 `request_headers` / `request_preview` 快照。`X-gtab-token` 是嵌入方会话凭据，不是链路 ID：只在 A → B 出现，B 不转发给 C，C 也不认识、不记录、不转发给 A。

公开 client 的 `WithTrace` 一次把两个 ID 带上，`Aggregate` / `ListPortals` 等调用都会自动注入：

```go
ctx := client.WithTrace(c.Request.Context(), requestID, gtabTraceID)
result, err := verifier.Aggregate(ctx, snapshot)
```

空值与非法值直接丢弃，不影响请求体与响应形状；两个头名常量是 `client.RequestIDHeader` / `client.GTabTraceIDHeader`。

`WHOTOKEN_DEBUG=1` 打开结构化日志：每个请求一行 `level=debug request_id=... event=http_access ...`，聚合链路另有 `aggregate_resolved` / `api_call` / `aggregate_done` / `introspect_done`。入站带 `X-Gtab-Trace-Id` 时这些行与失败日志额外带 `gtab_trace_id=...`；不带时日志格式与之前完全一致。默认 `0` 时不新增日志行；原有失败日志仍打，但带 `request_id` 且错误串已打码。日志只记令牌 SHA-256 前 8 字节的 `token_fp`，明文一律替换成 `<JWT>`。

```bash
WHOTOKEN_DEBUG=1 make air   # 本地后端
WHOTOKEN_DEBUG=1 ./start.sh # 部署包
make env                     # 查看当前 debug 开关
```

按任一链路 ID 过滤进程日志即可把入站、逐接口出站与上游日志串起来：`grep '<request-id>' /data/logs/whotoken/server_*.log` 或 `grep '<gtab-trace-id>' /data/logs/whotoken/server_*.log`。宿主把当前请求的 `X-Request-Id` 与 `X-Gtab-Trace-Id` 一起透传给 C，即可把 A→B→C 串成同一跳、同一会话。

## 构建与部署

单二进制构建（本地开发，读环境变量）：

```bash
make build
WHOTOKEN_LISTEN=127.0.0.1:9009 \
WHOTOKEN_CONFIG=$(pwd)/backend/config/portals.d \
WHOTOKEN_DB=$(pwd)/backend/data/whotoken.db \
./whotokend
curl -s http://127.0.0.1:9009/whotoken/healthz
```

部署包按目标平台打包（默认环境 prod、CGO=0，包内附带 sqlite3 命令行）：

```bash
make package:linux    # linux/amd64，发布到服务器
make package:mac      # darwin/arm64，本机验证
make package:linux-arm64   # linux/arm64（需 SQLITE3_BIN 指定 sqlite3）
make package:win      # windows/amd64
PACKAGE_ENV=test make package:linux   # 换环境文件（whotoken.test.conf）
make package:localDevMac   # 本机开发测试档：端口 19009/19090，固定 darwin/arm64
# 产物：dist/output/whotoken-<version>-<env>-<os>-<arch>.tar.gz
```

其它平台用 `make package PACKAGE_GOOS=<os> PACKAGE_GOARCH=<arch>`；无官方 sqlite3 工具包的平台加 `SQLITE3_BIN=/path/to/sqlite3`。

包内结构（一个二进制 + 一个配置文件）：

```text
whotoken/
├── bin/whotokend          # 目标平台二进制，静态、无 cgo
├── bin/sqlite3            # 官方 sqlite3 命令行（按目标平台自动下载）
├── whotoken.conf          # 唯一配置文件
├── web/                   # 前端静态页（也可由二进制内嵌）
├── config/portals.d/      # 门户实例配置样例
├── data/whotoken.db       # 可选：打包时的 SQLite 快照（含自定义实例）
├── start.sh               # 前台启动（exec 二进制）
├── sbin/server.sh         # 后台启停：start / stop / restart / status
└── LICENSE
```

日志不落在包内：四类日志固定写到 `whotoken.conf` 的 `WHOTOKEN_LOG_DIR`（默认 `/data/logs/whotoken`），`./sbin/server.sh` 每次执行都会打印日志位置。

解包启动：

```bash
tar -xzf dist/output/whotoken-<version>-prod-linux-amd64.tar.gz
cd whotoken
vi whotoken.conf         # 改监听地址、数据路径、日志路径
./start.sh               # 前台运行，Ctrl-C 停止
# 或后台运行：
./sbin/server.sh start
./sbin/server.sh status
./sbin/server.sh restart
./sbin/server.sh stop
curl -s http://127.0.0.1:9009/whotoken/healthz
```

`whotoken.conf` 是纯 KEY=VALUE，相对路径按配置文件所在目录解析，常用项：

```ini
WHOTOKEN_LISTEN=0.0.0.0:9009
WHOTOKEN_WEB_DIR=./web
WHOTOKEN_CONFIG=./config/portals.d
WHOTOKEN_DB=./data/whotoken.db
# 四类日志（server/access/error/debug）固定落在该绝对根目录下，按天分片为 <name>_YYYYMMDD.log
WHOTOKEN_LOG_DIR=/data/logs/whotoken
# 按天分片文件保留天数，默认 30
WHOTOKEN_LOG_RETENTION_DAYS=30
WHOTOKEN_DEBUG=0
# 0=登录页自动填入并提交 admin/admin9986；1=必须浏览器登录
WHOTOKEN_WEB_LOGIN_REQUIRED=0
```

进程环境变量优先于配置文件，部署到 systemd/容器时可只注入需要的项。`/whotoken/`、`/whotoken/portals/*` 与 `/whotoken/v1/*` 都由同一个 `whotokend` 提供，前端子路径回退到单页入口，不需要 nginx。交叉编译平台可用 `PACKAGE_GOOS` / `PACKAGE_GOARCH` 覆盖（默认 `linux` / `amd64`）。

`data/whotoken.db` 是标准 SQLite 单文件，**跨平台可直接复用**（Linux/Windows/macOS、x86/ARM 都是小端；无需转换）。打包时默认把当前开发库用 `sqlite3 VACUUM INTO` 生成一致性快照（含全部自定义实例，如 `tmicboot_prod`）；没装 `sqlite3` 时退化为直接复制，此时请先停服务。只发布部分实例时，先在 whotoken 配置清单里删掉多余实例再打包；也可用 `PACKAGE_DB=/path/to/xxx.db make package` 指定其它库。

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
	c := &client.Client{BaseURL: "http://127.0.0.1:9009/whotoken"}
	identity, err := c.Introspect(context.Background(), "jeecg-3.8.3-dataportal", " jwt.token.here ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("valid=%t user=%s org=%s roles=%v\n", identity.Valid, identity.Username, identity.OrgCode, identity.Roles)
}
```

`client.Token` 是历史兼容字段，当前内部工具模式不再发送。`BaseURL` 必须带 `/whotoken` 基座（服务端所有接口都在该前缀下，不占用根路径 `/v1`）；示例中的 `9009` 是 `local` 环境端口，实际取 `config/environments/whotoken.<env>.conf` 的 `WHOTOKEN_PORT`。

## 校验

```bash
make check   # go vet + go test + 前端 type-check
```
