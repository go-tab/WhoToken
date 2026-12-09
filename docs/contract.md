# WhoToken HTTP 契约

本文件是宿主与本服务之间的**契约真源**。契约变更先在此定稿并发版，宿主再升级 client。

**基座约定**：所有 API 与管理界面统一挂在 `/whotoken` 下（如 `POST /whotoken/v1/aggregate`、`GET /whotoken/v1/portals`、`GET /whotoken/healthz`）。根路径不暴露 API，避免在共享服务器上与其它项目争用 `/v1`。宿主配置的适配地址应带 `/whotoken`，例如 `http://127.0.0.1:9009/whotoken`。

当前工作区代码已启用**调试台权限模式**：管理界面与配置写操作需要登录，宿主验真链路仍无鉴权；与已发布的 `v0.1.2`（内部工具模式）和 `v0.1.1`（自身 Bearer 鉴权）都不同。

## 0. 链路与边界

```text
A（页面嵌入方）  URL 上写死 portal=<实例名> 与 <约定参数名>=<JWT>
  ↓
B（go-table1）  只配一个 WhoToken 服务地址；把收到的请求镜像原样 POST 给 C
  ↓
C（WhoToken）   query.portal 直接命中实例 → 按接口顺序逐条请求 → 结果列表返回 B
  ↓
B               把 identity / apis 放进页面变量池，并清理 strip_query 里的地址栏参数
```

- **没有 plan、catalog、路由分析与字段兜底**：`portal` 是 A 与 C 约定好的，命中哪个实例在请求到达时就已确定。
- B 不认识 jeecg / ruoyi，也不执行 JavaScript；脚本只在 C 的服务端运行。
- 每条接口有两个动态环节：**请求环节**（取约定令牌并组装请求）与**结果环节**（加工返回值），各由一段 JS 脚本实现；脚本留空则走登记的静态配置并原样返回响应。
- 每条接口是双层定义：**对标接口** `reference_path` 是模板给出的功能点基线（现场改名也不变）；**实际接口** `base_url` + `path` 是运行时真正请求的地址（含 host）。默认「对标接口模式」下实际路径取对标路径、host 跟随实例 `base_url`；现场为安全原因改了 API 名称或换了主机时，切到「自定义实际地址」，逐条改 `path` / `base_url`。
- 所有接口的返回值按顺序做成一个列表返回给 B，满足 B 的业务需要即可，C 不替 B 决定变量怎么命名。

通用约定：

- 默认只监听回环地址，不对公网开放；地址与端口由 `config/environment` 选中的环境文件决定；
- 宿主验真链路（`POST /whotoken/v1/introspect`、`POST /whotoken/v1/aggregate`）、`GET /whotoken/healthz` 与只读配置清单 `GET /whotoken/v1/portals` 不需要登录；配置写操作需要登录，用户管理仅管理员可用；调试台 Web 是否强制浏览器登录由 `WHOTOKEN_WEB_LOGIN_REQUIRED` 决定，默认 `0` 由登录页自动提交默认账户；
- 所有响应为 JSON，成功包一层 `{"code":0,"message":"ok","data":...}`；
- 门户令牌明文不得写入日志；日志只记令牌 SHA-256 前 8 字节指纹；请求预览与响应体里的令牌一律打码为 `<JWT>`；
- `/whotoken/` 由本服务直接提供静态调试台；`/` 302 到 `/whotoken/`；部署包通过 `WHOTOKEN_WEB_DIR` 指向包内 `web/`，无需 nginx。

## 权限与账户

- 首次启动在 `WHOTOKEN_DB` 指向的 SQLite 中写入默认管理员 `admin` / `admin9986`；密码用 PBKDF2-HMAC-SHA256 加盐哈希存储，不保存明文；
- `POST /whotoken/v1/auth/login` 接受 `{username,password}`，成功后下发 HttpOnly cookie `whotoken_session`（有效期 12 小时）；`POST /whotoken/v1/auth/logout` 注销，`GET /whotoken/v1/auth/session` 返回当前登录态及 `web_login_required`；
- 角色分 `admin` 与 `user`：管理员可通过 `GET/POST /whotoken/v1/users`、`PUT/DELETE /whotoken/v1/users/{username}` 新增账户、改密、改角色、启停与删除；普通用户只能使用调试台，不能管理账户或写配置；
- 系统至少保留一个启用的管理员；账户被停用或删除后，其旧会话立即失效；
- `WHOTOKEN_WEB_LOGIN_REQUIRED=0`（默认）时，未登录访问统一跳转 `/whotoken/login`；前端识别 `web_login_required=false` 后预填并提交 `admin` / `admin9986`，成功后进入配置清单。提交失败（改密、停用、网络异常等）时停留在登录页并展示错误，用户可手工修正后重试。登录页提供「使用其他账号登录」切入手工填写；左侧导航提供「退出登录 / 切换账号」，退出后在 `sessionStorage` 记录 `whotoken_manual_login=1`，本次浏览器标签页不再自动提交，登录页可点「恢复自动登录」清除该标记并重新提交默认账户。该标记仅影响前端自动提交，不改变服务端鉴权与会话有效期。
- `WHOTOKEN_WEB_LOGIN_REQUIRED=1`（也接受 `true` / `yes` / `on`）时，未登录访问调试台会跳转 `/whotoken/login`；登录页与静态资源免登录。
- 自动提交只发生在登录页前端，服务端不会静默建会话；裸 API 调用仍受 `requireAuth` / `requireAdmin` 保护，宿主验真接口不读该 cookie，请求/响应契约不变。

## 链路 ID 与日志

B 与 C 同属 go-tab 产品线，链路 ID 分两层，**互不替代**：

| 层 | 请求头 | 合法值 | 语义 |
| --- | --- | --- | --- |
| 单请求 | `X-Request-Id` | `^[A-Za-z0-9_-]{8,64}$` | 一次 HTTP 请求一个，B 的 access log、C 的日志、C 发给 A 的上游请求都按它对齐 |
| 分享会话 | `X-Gtab-Trace-Id` | `^[A-Za-z0-9_-]{8,128}$` | 一次外部门户嵌入会话（A → B → C → A）共用一个，与宿主 `gtab_trace_id` 同口径；可缺失，缺失时不生成替代值 |

| 项 | 约定 |
| --- | --- |
| 入站请求头 | 可选 `X-Request-Id` 与 `X-Gtab-Trace-Id`，合法值原样接收；宿主把当前请求的两个 ID 一起透传给 C，即可串起同一跳与同一会话 |
| 响应头 | 无论入站是否自带 ID，C 都回写 `X-Request-Id`：合法值原样，缺失或非法时本地生成 8 字节随机数的 hex；入站 `X-Gtab-Trace-Id` 合法时原样回写，缺失或非法时不回写该头 |
| 上游透传 | C 调用门户接口（`/whotoken/v1/aggregate`、`/whotoken/v1/introspect`、单接口调试）时把两个 ID 一起带给 A；两个头也出现在打码后的 `request_headers` 快照与 `request_preview` 里 |
| 日志开关 | `WHOTOKEN_DEBUG=1`（也接受 `true` / `yes` / `on`）打开结构化日志，默认 `0` |

`X-gtab-token` 是嵌入方会话凭据，**不是链路 ID**：只在 A → B 这一段出现，B 不转发给 C，C 也不认识、不记录、不转发给 A。需要把会话与 C 日志对齐时按 `X-Gtab-Trace-Id` 关联即可。C 的日志、响应与请求快照都不会出现 `X-gtab-token`。

公开 client 提供 `client.WithTrace(ctx, requestID, gtabTraceID)`：宿主把当前请求的 `request_id` 与 `gtab_trace_id` 放进 `ctx`，`Aggregate` / `ListPortals` 等调用会自动注入上面两个请求头；空值与非法值直接丢弃，请求体与响应形状不变。两个常量 `client.RequestIDHeader` / `client.GTabTraceIDHeader` 供宿主按名字取值，不要求宿主引用本仓 internal 实现。

`WHOTOKEN_DEBUG=1` 时每个入站请求一行 `level=debug request_id=... event=http_access method=... path=... status=... elapsed_ms=...`（只记 `path`，不记 query）；成功链路另有 `aggregate_unresolved` / `aggregate_resolved` / `api_call` / `aggregate_done` / `introspect_done`，逐接口记录 `portal` / `api` / `status` / `elapsed_ms` / `error`。入站带 `X-Gtab-Trace-Id` 时，这些行与失败日志额外带 `gtab_trace_id=...`，可按任一 ID 过滤；不带时日志格式与之前完全一致。

默认关闭时不新增任何日志行；原有失败日志仍输出，但补齐 `request_id` 并统一走令牌打码（`event=aggregate_api_failed` / `introspect_failed` / `introspect_rejected`）。日志只记令牌 SHA-256 前 8 字节的 `token_fp`，路径、错误串、请求预览与响应体里的令牌一律打码为 `<JWT>`；两个链路 ID 自身不含令牌。按链路 ID 过滤进程日志即可把 C 的入站、逐接口出站与宿主/上游日志串起来。

## GET /whotoken/healthz

返回 `{"status":"ok"}`（不带信封）。

## 实例配置

### GET /whotoken/v1/portals

返回 YAML demo 与 SQLite 配置合并后的实例清单，供调试台展示。**不含任何凭据**。

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "portals": [
      {
        "name": "jeecg-3.8.3-dataportal",
        "display_name": "JeecgBoot 3.8.3 · 数据门户",
        "category": "jeecgboot",
        "kind": "jeecg",
        "source": "yaml",
        "enabled": true,
        "base_url": "http://127.0.0.1:8080/jeecg-boot",
        "introspect_path": "/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}",
        "token_sources": ["query:jeecgtoken"],
        "third_type": "dataportal",
        "tenant_id": "0",
        "timeout_ms": 5000,
        "extra_json": "{}",
        "account_mode": "none",
        "account_rule": "",
        "account_mapping": "{}"
      }
    ]
  }
}
```

| 字段 | 含义 |
| --- | --- |
| `name` | 具体实例名，也是 `query.portal` 的值 |
| `display_name` | 页面显示名 |
| `category` | 产品分类标签，用于列表分组 |
| `kind` | 处理方式 / 模板类型，如 `jeecg`、`ruoyi` |
| `source` | `yaml`（默认，只读）/ `sqlite`（自定义，可编辑） |
| `enabled` | 是否参与聚合 |
| `token_sources` | 约定的令牌来源，按顺序取第一个非空值；第一个 `query:` 项的参数名就是 A 用的令牌参数名 |
| `account_mode` | 账号对接方式：`none` / `mapped` / `rule`，默认 `none`；见「用户信息表与开户规则」 |
| `account_rule` | 开户规则脚本源码，`account_mode=rule` 时生效 |
| `account_mapping` | 字段对照表（JSON 对象字符串），`account_mode=mapped` 时生效 |

合并规则：同名 YAML 由后加载文件覆盖；同名 SQLite 最终覆盖 YAML；最终清单里 `name` 唯一。

### POST /whotoken/v1/portals

新增一条 SQLite 配置，字段同上。同名创建会覆盖同名 YAML 默认配置；换名字即另存为新实例。响应 `data` 为新增后的实例对象，`source=sqlite`。

### PUT /whotoken/v1/portals/{name}

修改一条 SQLite 配置；请求体 `name` 与路径不同即为改名，同一事务里迁移 `portal_apis` 与起始接口标记。删除 YAML demo 不属于本接口能力。

### DELETE /whotoken/v1/portals/{name}

删除一条 SQLite 配置；同名 YAML 配置重新生效。

## POST /whotoken/v1/introspect

请求体 `{ "portal": "<实例名>", "token": "<门户 JWT>" }`，只做单次验真，返回归一身份。此调试接口不参与 `/whotoken/v1/aggregate` 链路。

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "valid": true,
    "username": "admin",
    "realname": "管理员",
    "org_code": "A01",
    "org_name": "总部",
    "depart_ids": "1,2",
    "roles": ["admin"],
    "reason": ""
  }
}
```

`valid=false` 表示门户判定令牌无效，不是传输错误，HTTP 仍为 200。

## POST /whotoken/v1/aggregate

供 B 在 A→B→C 链路中调用：**B 不理解门户语义，只把收到的原始请求快照原样转发给 C**。

请求体只有 `request`，没有顶层 `portal` / `token`：

```json
{
  "request": {
    "method": "GET",
    "url": "https://b.example.com/page?portal=jeecg-3.8.3-sb2&jeecgtoken=<JWT>",
    "path": "/page",
    "query": { "portal": "jeecg-3.8.3-sb2", "jeecgtoken": "<JWT>" },
    "headers": { "X-Access-Token": "<JWT>" },
    "cookies": {}
  }
}
```

字段说明：

- `query.portal` 必填，值必须是启用的实例名；C 直接查表，**不做任何路由分析**；
- 令牌按实例的 `token_sources` 顺序取（`query:<name>` / `header:<name>` / `cookie:<name>`），第一个非空值即生效；超过 4096 字符不参与解析；
- `method` / `url` / `path` 只用于保留原始上下文，并原样传给请求脚本；
- `headers` / `cookies` 只是请求快照；
- 顶层可选对象 `account`（场景标注）见「用户信息表与开户规则」；不带时等价于不需要建号，原有行为不变。

处理顺序（固定，不可被脚本改变）：

1. 按 `portal` 命中实例；找不到或令牌缺失时返回 HTTP 200、`identity.valid=false`、`reason` 说明原因、`apis=[]`；
2. 读该实例 `portal_apis` 中 `enabled=true` 的接口，按 `sort_order, id` 排序；每条接口用「实际接口」地址（接口级 `base_url` 覆盖优先，否则实例 `base_url`）加 `path` 发请求；
3. 逐条同步执行「请求脚本 → 受控 HTTP 调用 → 结果脚本」；
4. 把每条结果的 `output` 按接口顺序整理进列表返回给 B。

响应 `data`：

```json
{
  "portal": { "name": "jeecg-3.8.3-sb2", "display_name": "本地 JeecgBoot", "kind": "jeecg" },
  "token_source": "query:jeecgtoken",
  "strip_query": ["portal", "jeecgtoken"],
  "identity": {
    "valid": true,
    "username": "admin",
    "realname": "管理员",
    "org_code": "A01",
    "org_name": "总部",
    "permissions": ["system:user:list"]
  },
  "verification": { "schema_version": 1, "status": "ok", "reason_code": "OK", "reason": "", "fields": { "...": "..." } },
  "user_table": { "status": "skipped", "mode": "none", "fields": {}, "reason": "宿主未标注需要建号" },
  "apis": [
    {
      "name": "introspect",
      "display_name": "令牌验真",
      "targets": ["valid", "username", "realname", "org_code"],
      "status": 200,
      "elapsed_ms": 12,
      "request_method": "GET",
      "request_url": "http://127.0.0.1:8080/jeecg-boot/sys/thirdLogin/getLoginUser/<JWT>/dataportal/0",
      "request_headers": { "X-Access-Token": "<JWT>" },
      "request_body": "",
      "response_headers": { "Content-Type": "application/json" },
      "request_preview": "GET http://127.0.0.1:8080/jeecg-boot/sys/thirdLogin/getLoginUser/<JWT>/dataportal/0",
      "body": "{\"success\":true,\"result\":{\"userInfo\":{\"username\":\"admin\"}}}",
      "output": { "valid": true, "username": "admin", "realname": "管理员" },
      "truncated": false,
      "error": ""
    }
  ]
}
```

| 字段 | 含义 |
| --- | --- |
| `portal` | 命中的实例摘要 |
| `token_source` | 命中的令牌来源名，不含令牌明文 |
| `strip_query` | C 建议 B 从地址栏抹掉的参数名：固定 `portal` 加所有 `query:<name>` 来源 |
| `identity` | 页面变量池候选：只汇总**配置了结果脚本**且成功（2xx、无错误）的接口 `output` 对象，按接口顺序浅合并、先到先得；结果脚本的 `_identity` 对象可显式覆盖已有字段；`valid` 保证是布尔值（脚本未给定时取「全部接口成功」）；`depart_ids` 保持逗号分隔字符串 |
| `verification` | 带自描述的动态字段信封：`schema_version` / `status` / `reason_code` / `reason` / `fields`；`sql_key` 等映射由本服务维护 |
| `user_table` | 用户信息表及其生成状态，见「用户信息表与开户规则」；老宿主忽略即可 |
| `apis` | 按执行顺序排列的接口结果列表，失败项也保留 |

`apis[]` 字段：

| 字段 | 含义 |
| --- | --- |
| `name` / `display_name` / `targets` | 接口标识、显示名、取值锚点（与接口登记一致） |
| `status` / `elapsed_ms` | 上游 HTTP 状态与耗时；不可达时为 `0` |
| `request_method` / `request_url` | 实际发出的请求方法与完整地址（含 host），令牌打码为 `<JWT>` |
| `request_headers` / `request_body` | 实际发出的请求头与请求体，令牌打码为 `<JWT>`；字段始终是对象 / 字符串，失败时也保留 |
| `response_headers` | 上游返回头，按 header 名合并成对象；回显的令牌同样打码为 `<JWT>` |
| `request_preview` | 打码后的完整请求预览（方法 + 地址 + 请求头 + 请求体） |
| `body` | 打码后的原始响应，最多 64 KiB，`truncated=true` 表示已截断 |
| `output` | 结果脚本加工后的 JSON；没有结果脚本时为解析后的响应（解析失败时是原始文本） |
| `error` | 请求失败、上游非 2xx 或脚本失败的原因；其他接口继续执行 |

`request_method` / `request_url` / `request_headers` / `request_body` / `response_headers` 与 `request_preview` 都是**打码后的快照**：真实令牌只用于服务端发出的那一次 HTTP 请求，不进入日志、不进入响应。请求脚本失败（还没拼出请求）时这些字段为空串 / 空对象；上游不可达时仍会把已拼好的请求信息带回来，便于定位目标地址。

失败隔离：单条接口不可达 / 非 2xx / 脚本报错只写进该条的 `error`，不中断后续接口，整体仍返回 HTTP 200；失败项不参与 `identity` 汇总。

错误状态：

| HTTP | code | 含义 |
| --- | --- | --- |
| 400 | `PORTAL_BIND_ERROR` | 请求体无法解析 |
| 429 | `PORTAL_RATE_LIMITED` | 触发 IP 限流 |
| 500 | `PORTAL_CONFIG_ERROR` | 配置或接口清单读取失败 |

## 用户信息表与开户规则

本节描述「把外部用户资料整理成宿主能直接用来建号的**用户信息表**」的契约。
宿主只标注「这次要不要建号」，其余整理工作在本服务完成；接新的第三方平台只改实例配置与规则，不改宿主代码。
本节只定义请求/响应与配置字段，不涉及任何具体客户的部门、角色或菜单取值。

**兼容性**：本节所有字段都是可选的。宿主不带场景标注、或实例的账号对接方式为 `none` 时，响应只多出一个 `user_table.status="skipped"`，原有 `identity` / `verification` / `apis` / `strip_query` 形状与取值完全不变；老宿主忽略该字段即可。

### 实例上的两个配置字段

| 字段 | 含义 |
| --- | --- |
| `account_mode` | **账号对接方式**：`none`（默认，不生成用户信息表）/ `mapped`（按字段对照表生成）/ `rule`（跑开户规则脚本生成）。与 `kind`（门户技术类型）正交，互不影响。 |
| `account_rule` | 开户规则脚本源码，`account_mode=rule` 时生效；纯计算 JS，导出函数 `account(ctx)`。 |
| `account_mapping` | 字段对照表，`account_mode=mapped` 时生效；JSON 对象，键是用户信息表的字段名，值是从验真身份字段取值的来源名（支持 `字段名` 或 `固定值::xxx`）。 |

三个字段随 `GET /whotoken/v1/portals` 返回，随 `POST/PUT /whotoken/v1/portals` 保存。**不含任何凭据**。

### 宿主请求里的场景标注

`POST /whotoken/v1/aggregate` 请求体增加一个可选顶层对象 `account`（与 `request` 平级）：

```json
{
  "request": { "...": "..." },
  "account": { "needed": true, "scene": "portal-direct-page" }
}
```

| 字段 | 含义 |
| --- | --- |
| `needed` | 宿主判断本次是否要建本地账号。缺省 `false`。 |
| `scene` | 宿主自己写的场景名，只作标注；本服务**不解释、不据此改变验真行为**，原样放进规则 `ctx` 供规则自行使用。 |

判断场景的依据（页面发布模式、是否公开分享页、是否已有登录会话等）由宿主服务端决定，前端不自行宣告。
不需要建号的场景（`sql_scoped` 页面、公开分享页、已有会话）不带 `account` 或带 `needed=false`。

### 响应里的用户信息表

`data` 增加 `user_table`：

```json
{
  "user_table": {
    "status": "ok",
    "mode": "rule",
    "fields": {
      "username": "admin",
      "display_name": "管理员",
      "source": "external-portal",
      "status": "active",
      "org_code": "A01",
      "org_name": "示例组织",
      "department_ids": ["A01-02"],
      "roles": ["report-viewer"],
      "portal": "jeecg-3.8.3-sb2"
    },
    "reason": ""
  }
}
```

| 字段 | 含义 |
| --- | --- |
| `status` | `ok` 生成成功 / `skipped` 本次不生成 / `failed` 规则或配置有问题 |
| `mode` | 本次实际生效的账号对接方式 |
| `fields` | **用户信息表本体**；`status != ok` 时为 `{}` |
| `reason` | `failed` 时说明原因；不含令牌、密码等凭据 |

`skipped` 的条件：宿主未标注需要建号、`account_mode=none`、`identity.valid=false`。
`failed` 的条件：已启用 `rule` 但未配置开户规则、脚本编译/执行失败、超时、输出裁剪后不是对象、对照表不是 JSON 对象、返回值超限。
`failed` **不影响验真结果**：`identity` / `verification` / `apis` 照常返回，整体仍是 HTTP 200。

**用户信息表的字段名由使用的人自己配置**，本服务不规定必须叫什么，也不判断这个人该有什么权限。
内置的默认规则给出一套中性常用字段（用户名、显示名、邮箱、来源、状态、组织编码、组织名称、部门、角色、外部账号 ID、实例名、场景标注等），
不写死任何宿主的部门 ID、角色码或菜单名；这些私有语义留在宿主自己的配置里。
`fields` 与 `identity` / `verification` **并存，不互相替换**，老字段一律不动。

### 开户规则 `account(ctx)`

- 函数名 `account`，与接口级 `build` / `handle` 并列、互相独立；
- 输入 `ctx`：`{ portal, instance_kind, account_mode, account_scene, identity, verification, apis, prev }`
  （`identity` 是归一后的身份字段，`verification` 是字段信封，`apis` 是本次接口结果列表，`prev` 是接口产出的只读快照）；
- 返回一个**普通对象**作为用户信息表；返回非对象一律判 `failed`；
- 纯计算：不发网络请求、不读文件、不写库、无定时器；沿用现有 goja 引擎的 1 秒超时、受限 VM、源码上限 32 KiB 与返回值裁剪（层级 ≤6、对象 ≤64 键、数组 ≤256 项、字符串 ≤4096 字）；
- 输出里的凭据类键名（`token` / `password` / `secret` 等）一律丢弃；
- 规则只在服务端运行，宿主不执行脚本。

`/whotoken/v1/scripts/validate` 增加可选字段 `account_rule`，只编译校验、不保存、不发请求；实例新增/编辑时服务端同样自动校验。
调试台可编辑规则；独立的预览与试跑属于后续阶段，当前不提供。

## 接口级两段脚本

每条接口登记上可以有两段独立脚本，都是纯计算的 JavaScript，运行在受限 goja VM 中：**不发网络请求、不读文件、无定时器，单次执行上限 1 秒，源码上限 32 KiB**。HTTP 调用、超时、禁止重定向、64 KiB 响应上限、令牌打码与失败隔离仍由 Go 负责。

### ① 请求环节 `build(request, ctx)`

输入：

- `request`：上文的原始请求快照（`method` / `url` / `path` / `query` / `headers` / `cookies`）；
- `ctx`：`{ portal, base_url, instance_base_url, reference_path, token, token_param, token_source, third_type, tenant_id, name, method, path, headers, body, targets, prev }`。其中 `token` 是 Go 按约定已取好的令牌，`token_param` 是 A 用的参数名（如 `jeecgtoken`）；`method` / `path` / `headers` / `body` 是该接口登记的**实际接口**配置；`reference_path` 是不随现场改名变化的模板对标路径；`base_url` 是这一条接口生效的 host（接口级覆盖优先，否则 `instance_base_url`），`instance_base_url` 是实例 `base_url`；`prev` 是先前成功接口产出的只读快照，见「接口间读取与 identity 显式覆盖」。

返回这一条接口的请求定义：

```js
function build(request, ctx) {
  var token = (request.query || {})[ctx.token_param] || ctx.token || '';
  return {
    token: token,
    method: ctx.method,
    path: ctx.path,
    base_url: '',  // 可选：覆盖这一条接口的实际 host；留空沿用登记/实例 host
    headers: ctx.headers,
    body: ctx.body
  };
}
```

| 字段 | 约束 |
| --- | --- |
| `token` | 字符串，≤4096；留空时沿用 `ctx.token` |
| `method` | `GET`/`POST`/`PUT`/`PATCH`/`DELETE`/`HEAD`，缺省 `GET` |
| `path` | 必填，以 `/` 开头的相对路径，禁止绝对 URL 与 `..` 段 |
| `base_url` | 可选，合法的 `http/https` 主机地址，不能带凭据、查询串或片段；留空时沿用接口登记的 `base_url`，都为空才跟随实例 `base_url` |
| `headers` | 字符串到字符串对象，最多 16 项 |
| `body` | ≤64 KiB |

Go 把 `path` 拼到生效 host 下（脚本 `base_url` → 接口登记 `base_url` → 实例 `base_url`），并在真正发请求时替换 `{token}`、`{thirdType}`、`{tenantId}` 占位符；预览里 `{token}` 打码为 `<JWT>`。脚本留空时，直接按登记的 `base_url` / `method` / `path` / `headers_json` / `body_template` 发请求。

### ② 结果环节 `handle(response, ctx)`

输入 `response` 为 `{ name, display_name, status, elapsed_ms, body, parsed, error }`：`body` 已打码，`parsed` 是解析后的 JSON（解析失败为 `null`）。`ctx` 与请求环节相同，也包含 `prev` 只读快照。返回任意 JSON 值，作为该接口的 `output`。

```js
function handle(response, ctx) {
  var r = response.parsed || {};
  var u = (r.result && r.result.userInfo) || r.userInfo || {};
  return { valid: r.success === true, username: u.username || '', realname: u.realname || '' };
}
```

返回值会被限制为可安全返回给宿主的 JSON（层级 ≤6、对象 ≤64 键、数组 ≤256 项、字符串 ≤4096 字），并丢弃 `token` / `password` / `secret` 等凭据类字段。脚本留空时 `output` 就是解析后的响应本身。

### 接口间读取与 identity 显式覆盖

`/whotoken/v1/aggregate` 按顺序执行接口。`build(request, ctx)` 与 `handle(response, ctx)` 的 `ctx.prev` 是执行到当前接口前、已完成且成功的接口产出快照，形状为 `{ "<接口名>": <output> }`。只有配置了结果脚本、HTTP 2xx、无 `error` 的接口会进入 `prev`；当前接口、失败接口与无结果脚本接口都不在其中。`output` 是经脚本安全裁剪后的 JSON，且已剔除 `_identity`；`prev` 不含令牌、请求头、请求体、响应头、原始响应、`token_source` 或 `request` 镜像。每次脚本执行拿到独立副本，脚本修改 `prev` 不会影响后续接口或 `identity`。

例如先验真取得 `username`，再按用户名查部门并显式覆盖 `depart_ids`：

```js
function build(request, ctx) {
  var username = ((ctx.prev.introspect || {}).username) || '';
  return {
    token: ctx.token,
    method: ctx.method,
    path: ctx.path.replace('{username}', encodeURIComponent(username)),
    headers: ctx.headers,
    body: ctx.body
  };
}

function handle(response, ctx) {
  var r = response.parsed || {};
  var ids = Array.isArray(r.result) ? r.result : [];
  var joined = ids.join(',');
  return { depart_ids: joined, _identity: { depart_ids: joined } };
}
```

`handle` 返回值中的 `_identity` 是保留字段：必须是对象；其键值按脚本安全规则裁剪后覆盖 `identity` 中同名字段，覆盖发生在普通字段的「先到先得」合并之后。`_identity` 不会出现在 `apis[].output`、`ctx.prev` 或响应体的 `output` 里；仍受既有安全限制，凭据类键名会被丢弃。`depart_ids` 在 `identity` 中保持逗号分隔字符串；需要覆盖时脚本应主动把数组 join 成字符串。

### POST /whotoken/v1/scripts/validate

只编译校验两段脚本草稿，不保存、不发请求。

```json
{
  "request_script": "function build(request, ctx) { ... }",
  "response_script": "function handle(response, ctx) { ... }",
  "account_rule": "function account(ctx) { ... }"
}
```

`account_rule` 可选，只校验导出的 `account(ctx)`；省略时不校验规则。
成功返回 `{"valid": true}`；源码超限、编译失败或缺少导出函数返回 400 `SCRIPT_INVALID`。接口新增/编辑、实例新增/编辑时服务端也会自动做同样的校验。

## 单实例接口列表

调试台前端分两级、单实例下再分三个独立页面，都是前端路由，静态服务对 `/whotoken/portals/*` 回退 `index.html`：

| 页面 | 路径 | 内容 |
| --- | --- | --- |
| 配置清单 | `/whotoken/` | 全部实例的新增 / 编辑 / 删除入口 |
| 实例配置 | `/whotoken/portals/{name}`（等价 `/whotoken/portals/{name}/instance`） | 只放实例字段表单与只读摘要 |
| 接口配置 | `/whotoken/portals/{name}/apis?api=<接口标识>` | 只放接口登记、双层定义与两段脚本 |
| 调试台 | `/whotoken/portals/{name}/debug?tab=<tab>` | 只放调用与结果，按内容分四个 tab |

`?api=` 用于接口配置页锁定选中接口，也用于从接口配置页跳到调试台的「单接口调试」tab；`?tab=`（`sequence` / `single` / `preview` / `contract`）记住调试台当前 tab。两者都属于前端路由状态，不进 HTTP 契约。旧链接 `/whotoken/portals/{name}?api=<接口标识>` 会自动规范成接口配置页路径并保留选中接口。

一个实例可登记多条外部接口，全部存在配置库中；按 `sort_order, id` 顺序执行。接口清单不改变 `/whotoken/v1/introspect` 的行为。

### GET /whotoken/v1/portals/{name}/apis

返回实例信息、约定令牌参数名与接口清单。首次访问某实例时写入一条由验真配置派生的起始接口（带两段默认脚本），删除后不自动重建。

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "portal": { "name": "jeecg-3.8.3-dataportal", "base_url": "http://127.0.0.1:8080/jeecg-boot" },
    "token_param": "jeecgtoken",
    "apis": [
      {
        "id": 1,
        "portal_name": "jeecg-3.8.3-dataportal",
        "name": "introspect",
        "display_name": "令牌验真",
        "purpose": "验真",
        "targets": ["valid", "username", "realname", "org_code", "org_name", "depart_ids", "roles"],
        "method": "GET",
        "path": "/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}",
        "reference_path": "/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}",
        "base_url": "",
        "headers_json": "{}",
        "body_template": "",
        "request_script": "function build(request, ctx) { ... }",
        "response_script": "function handle(response, ctx) { ... }",
        "description": "由模板生成",
        "enabled": true,
        "sort_order": 0,
        "updated_at": "2026-12-06T00:00:00Z"
      }
    ]
  }
}
```

接口字段：

| 字段 | 说明 |
| --- | --- |
| `id` | 自增主键 |
| `portal_name` | 所属实例名 |
| `name` | 接口标识，同一实例内唯一；也是更新/删除/调试的路径键 |
| `display_name` / `purpose` / `description` | 页面展示与说明 |
| `targets` | 取值锚点数组，只是标注；汇总由结果脚本决定，改名/换路径不影响 |
| `reference_path` | **对标接口**：模板给出的标准功能点路径，现场改名 API 时保持不变；留空时后端以 `path` 回填 |
| `method` / `path` / `base_url` | **实际接口**：运行时真正请求的方法、相对路径与 host 覆盖；`base_url` 留空表示跟随实例 `base_url` |
| `headers_json` / `body_template` | 静态请求头与请求体，支持 `{token}`、`{thirdType}`、`{tenantId}` |
| `request_script` / `response_script` | 两段脚本源码，留空表示不用脚本 |
| `enabled` | 是否参与顺序执行 |
| `sort_order` | 排序值，小的先执行 |
| `updated_at` | 最后修改时间 |

### 对标接口 / 实际接口

模板给出的是功能点，不是现场的最终 URL。每条接口登记拆成两层：

| 层 | 字段 | 含义 |
| --- | --- | --- |
| 对标接口 | `reference_path` | 模板标准路径，代表「这个功能点一定存在」；现场改 API 名称或加安全前缀时不跟着改 |
| 实际接口 | `base_url` + `path` | 运行时真正请求的地址，包含 host；`base_url` 为空时使用实例 `base_url` |

默认（模板套用、新增接口、旧库迁移）都是**对标接口模式**：`path = reference_path`、`base_url` 为空，实际地址 = 实例 `base_url` + `reference_path`。现场为安全原因改名或换主机时，把 `path` / `base_url` 改成实际值即进入自定义模式，对标接口保持不变，功能点仍可核对。实例级 host 在 `PUT /whotoken/v1/portals/{name}` 的 `base_url` 修改，接口级 host 在接口 CRUD 的 `base_url` 修改；请求脚本还能用 `base_url` 再覆盖一次（优先级：脚本 > 接口登记 > 实例）。

`base_url` 必须是 `http/https` 开头、带主机名且不含凭据 / 查询串 / 片段的地址；`path` 与 `reference_path` 都必须是以 `/` 开头的相对路径。管理端点只由内置调试台使用，公开 Go client 不暴露接口写入。

旧库升级时自动补 `reference_path` / `base_url` 两列，并把空的 `reference_path` 回填为当时的 `path`，不覆盖已有值。

### POST /whotoken/v1/portals/{name}/apis

新增一条接口，请求体同上（不含 `id`/`portal_name`/`updated_at`）。`201` 返回新增后的接口对象。

### PUT /whotoken/v1/portals/{name}/apis/{api}

修改一条接口；请求体 `name` 与路径不同即为改名，同一实例内新标识不得重复。

### DELETE /whotoken/v1/portals/{name}/apis/{api}

删除一条接口。删除实例时其接口一并清理。

### POST /whotoken/v1/portals/{name}/apis/template

按实例 `kind` 重建**默认接口列表**（`jeecg` 3 条、`ruoyi` 2 条、其他 1 条），每条都带两段默认脚本。此操作会替换该实例的全部接口登记，调用前需确认。响应 `data` 为 `{ "portal": "<名称>", "apis": [...] }`。

### POST /whotoken/v1/portals/{name}/apis/{api}/debug

用令牌单跑一条接口，同样走「请求脚本 → HTTP → 结果脚本」两个环节。请求体 `{ "token": "<门户 JWT>" }`，响应 `data` 形状与 `apis[]` 单项一致。

约束：目标地址按「脚本 `base_url` → 接口登记 `base_url` → 实例 `base_url`」取生效 host 再加实际 `path` 拼出，接口登记的 host 覆盖必须是合法 `http/https` 地址；请求预览打码；响应体最多 64 KiB；超时取实例 `timeout_ms`；IP 限流与 `/whotoken/v1/introspect` 相同。

### 调试台的地址展示与结果 tab

调试台在「顺序调用」「单接口调试」两个 tab 里，会按接口登记在**浏览器本机**实时拼出真实请求地址：令牌输入框每变化一次就重算一次，列出本次会请求的每条启用接口，并展开请求头与请求体（令牌可能在路径里，也可能在 `X-Access-Token` 这类请求头里）。默认显示用户填入的真实令牌，可勾选「在本机显示真实令牌」开关切回 `<JWT>` 打码视图。这是纯前端展示，令牌明文不写回服务端、不进日志、不进响应体；服务端返回的 `request_url` / `request_headers` / `request_preview` 等字段始终打码，前端可在本机把 `<JWT>` 还原成刚提交的令牌以便逐字核对。若请求脚本在运行期改写了 `method` / `path` / `headers` / `body`，页面上的实时地址只是登记配置的预拼，实际发出的请求以返回结果为准。

请求返回后，单接口调试结果与顺序调用里的**每一条**接口结果都按四个 tab 分开展示，且「返回内容」固定是第一个 tab：

| tab | 内容 |
| --- | --- |
| 返回内容 | `output`（结果脚本产出）与原始响应 `body`、截断提示 |
| 返回头 | `response_headers`，按 header 名排序 |
| 请求信息 | `request_method` + `request_url`、请求体、状态 / 耗时、完整 `request_preview` |
| 请求头 | `request_headers`，按 header 名排序 |

### 错误状态（接口清单与脚本）

| HTTP | code | 含义 |
| --- | --- | --- |
| 400 | `PORTAL_SAVE_ERROR` | 接口字段校验或保存失败 |
| 400 | `SCRIPT_INVALID` | 脚本源码超限、编译失败或缺少导出函数 |
| 404 | `PORTAL_UNKNOWN` | 实例或接口不存在 |
| 429 | `PORTAL_RATE_LIMITED` | 触发 IP 限流 |
| 502 | `PORTAL_UPSTREAM_ERROR` | 接口不可达或请求构造失败 |

## 配置来源

### YAML demo

`WHOTOKEN_CONFIG` 指向目录（扫描 `*.yaml`/`*.yml`）或单文件，本地开发默认 `backend/config/portals.d`。YAML 是默认底座，文件只读；实例配置页修改默认实例会生成同名 SQLite 覆盖配置，不改 YAML 文件。

### SQLite 可编辑配置

`WHOTOKEN_DB` 指向 SQLite 数据库文件，默认 `backend/data/whotoken.db`。表在首次启动时自动创建，并自动补齐 `portals.category`、`portals.token_sources`、`portals.tested`、`portal_apis.targets`、`portal_apis.request_script` / `response_script` 与 `portal_apis.reference_path` / `base_url` 字段；空脚本会补上默认两段脚本，空的 `reference_path` 会回填为当时的 `path`。迁移只补空值，不会覆盖已保存的脚本与对标路径；已有库要刷新默认脚本，可在接口配置页点击「套用默认模板」。

配置字段：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `name` | 是 | 具体实例名，建议「平台族 + 版本 + 特殊配置」 |
| `display_name` | 否 | 页面显示名 |
| `category` | 否 | 产品分类标签；缺省时 `jeecg → jeecgboot`，`ruoyi → ruoyi` |
| `enabled` | 是 | false 不参与聚合 |
| `tested` | 否 | true 已联调、可进入详情与调试台；false 仅保留编辑入口；缺省 true |
| `kind` | 否 | 处理方式 / 模板类型，缺省 `jeecg` |
| `base_url` | 是 | 门户后端地址，含 scheme/host/port/上下文路径 |
| `introspect_path` | 视插件 | 验真路径模板，支持 `{token}`/`{thirdType}`/`{tenantId}` |
| `token_sources` | 否 | 约定令牌来源数组，缺省 `["query:jeecgtoken"]` |
| `third_type` | 否 | jeecg 缺省 `dataportal` |
| `tenant_id` | 否 | 缺省 `0` |
| `timeout_ms` | 否 | 缺省 5000 |
| `extra_json` | 否 | 扩展字段 JSON 对象，缺省 `{}` |

## 已移除的能力

旧版本的 `/whotoken/v1/rules*`、全局 `aggregate` 规则（`plan` / `summarize`）、`GET /whotoken/v1/aggregate/catalog` 与 `/whotoken/v1/rules/{name}/debug` 已全部移除，返回 404。实例路由不再由规则决定，也不再有基于别名字段的递归汇总兜底；形状加工统一放到每条接口的结果脚本里。
