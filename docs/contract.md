# WhoToken HTTP 契约

本文件是宿主与本服务之间的**契约真源**。契约变更先在此定稿并发版，宿主再升级 client。

当前工作区代码已进入**内部工具模式**，与已发布的 `v0.1.1` 不同：不再有自身 Bearer 鉴权。

约定：

- 默认监听 `127.0.0.1:19080`，不对公网开放；
- 当前阶段所有 HTTP API 不需要自身鉴权；
- 所有响应为 JSON，成功包一层 `{"code":0,"message":"ok","data":...}`；
- 门户令牌明文不得写入日志；日志只记令牌 SHA-256 前 8 字节指纹；
- `/whotoken/` 由本服务直接提供静态调试台；`/` 302 到 `/whotoken/`；部署包通过 `WHOTOKEN_WEB_DIR` 指向包内 `web/`，无需 nginx。

## GET /healthz

返回 `{"status":"ok"}`（不带信封）。

## GET /v1/portals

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
        "third_type": "dataportal",
        "tenant_id": "0",
        "timeout_ms": 5000,
        "extra_json": "{}"
      }
    ]
  }
}
```

字段含义：

| 字段 | 含义 |
| --- | --- |
| `name` | 具体实例名，也是 `/v1/introspect` 的 `portal` 值 |
| `display_name` | 页面显示名 |
| `category` | 产品分类标签，用于列表分组 |
| `kind` | 插件类型 |
| `source` | 配置来源 |
| `enabled` | 是否参与验真 |

`source` 取值：

| 值 | 含义 | 调试台显示 |
| --- | --- | --- |
| `yaml` | 默认配置，只读 | 「默认」 |
| `sqlite` | 页面可编辑配置 | 「自定义」 |

页面文案与 API 取值分开：调试台只显示「默认」/「自定义」，宿主按上表理解技术取值。

合并规则：

- 同名 YAML 由后加载文件覆盖前加载文件；
- 同名 SQLite 最终覆盖 YAML，并返回 `source=sqlite`；
- `name` 在最终清单里唯一。

## POST /v1/portals

新增一条 SQLite 配置。请求体：

```json
{
  "name": "jeecg-3.8.3-dataportal",
  "display_name": "本地 JeecgBoot",
  "category": "jeecgboot",
  "enabled": true,
  "kind": "jeecg",
  "base_url": "http://127.0.0.1:8080/jeecg-boot",
  "introspect_path": "/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}",
  "third_type": "dataportal",
  "tenant_id": "0",
  "timeout_ms": 5000,
  "extra_json": "{}"
}
```

响应 `data` 为新增后的实例对象，`source=sqlite`。

## PUT /v1/portals/{name}

修改一条 SQLite 配置。路径中的 `name` 是配置键，不允许通过请求体改名；请求体字段同 `POST /v1/portals`。

删除 YAML demo 配置不属于本接口能力。

## DELETE /v1/portals/{name}

删除一条 SQLite 配置。YAML demo 不受影响；同名 SQLite 配置被删除后，YAML 配置重新生效。

## POST /v1/introspect

请求体：

```json
{ "portal": "jeecg-3.8.3-dataportal", "token": "<门户 JWT>" }
```

字段 `portal` 为配置里的实例名，`token` 为门户带出的令牌明文。兼容别名 `jeecgtoken`：当 `token` 为空时取 `jeecgtoken`。

响应 `data` 为归一身份：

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

`valid=false` 表示门户判定令牌无效，`reason` 给出截断后的原因；这**不是**传输错误，HTTP 状态仍为 200。

错误状态：

| HTTP | code | 含义 |
| --- | --- | --- |
| 400 | `PORTAL_BIND_ERROR` | 请求体无法解析 |
| 400 | `PORTAL_SAVE_ERROR` | 配置校验或保存失败 |
| 404 | `PORTAL_UNKNOWN` | 未配置该门户 |
| 404 | `PORTAL_SAVE_ERROR` | 更新的 SQLite 配置不存在 |
| 429 | `PORTAL_RATE_LIMITED` | 触发 IP 限流 |
| 500 | `PORTAL_CONFIG_ERROR` | 配置加载失败 |
| 502 | `PORTAL_UPSTREAM_ERROR` | 门户不可达或响应格式异常 |

## 配置来源

### YAML demo

`WHOTOKEN_CONFIG` 指向目录（扫描 `*.yaml`/`*.yml`）或单文件，本地开发默认 `backend/config/portals.d`。YAML 是默认底座，页面只读。

### SQLite 可编辑配置

`WHOTOKEN_DB` 指向 SQLite 数据库文件，默认 `backend/data/whotoken.db`。表在首次启动时自动创建，并自动补齐 `category` 字段。

配置字段：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `name` | 是 | 具体实例名，建议「平台族 + 版本 + 特殊配置」 |
| `display_name` | 否 | 页面显示名 |
| `category` | 否 | 产品分类标签；缺省时 `jeecg → jeecgboot`，`ruoyi → ruoyi` |
| `enabled` | 是 | false 不参与验真 |
| `kind` | 否 | 插件类型，缺省 `jeecg`；合法性由注册表动态校验 |
| `base_url` | 是 | 门户后端地址，含 scheme/host/port/上下文路径 |
| `introspect_path` | 视插件 | 验真路径模板，支持 `{token}`/`{thirdType}`/`{tenantId}` |
| `third_type` | 否 | jeecg 缺省 `dataportal` |
| `tenant_id` | 否 | 缺省 `0` |
| `timeout_ms` | 否 | 缺省 5000 |
| `extra_json` | 否 | 扩展字段 JSON 对象，缺省 `{}` |
