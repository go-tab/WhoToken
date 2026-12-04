# WhoToken HTTP 契约

本文件是宿主与本服务之间的**唯一契约真源**。变更先在此定稿并发版，宿主再升级 client。

约定：

- 默认监听 `127.0.0.1:19080`，不对公网开放；
- 除 `/healthz` 外所有请求需带 `Authorization: Bearer <WHOTOKEN_TOKEN>`；令牌不匹配 fail-closed；
- 所有响应为 JSON，成功包一层 `{"code":0,"message":"ok","data":...}`（与宿主统一信封一致）；
- 令牌明文不得写入日志；日志只记令牌 SHA-256 前 8 字节指纹。
- `/whotoken/` 由本服务直接提供静态调试台；`/` 302 到 `/whotoken/`；部署包通过 `WHOTOKEN_WEB_DIR` 指向包内 `web/`，无需 nginx。

## GET /healthz

返回 `{"status":"ok"}`（不带信封）。

## GET /v1/portals

返回已启用门户的接线摘要，供调试台展示。**不含任何凭据**。

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "portals": [
      {
        "name": "jeecgboot",
        "kind": "jeecg",
        "base_url": "http://127.0.0.1:8080/jeecg-boot",
        "introspect_path": "/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}",
        "third_type": "dataportal",
        "tenant_id": "0"
      }
    ]
  }
}
```

## POST /v1/introspect

请求体：

```json
{ "portal": "jeecgboot", "token": "<门户 JWT>" }
```

字段 `portal` 为配置里的门户名，`token` 为门户带出的令牌明文。兼容别名 `jeecgtoken`：当 `token` 为空时取 `jeecgtoken`。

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
| 401 | `UNAUTHORIZED` | Bearer token 不匹配 |
| 404 | `PORTAL_UNKNOWN` | 未配置该门户 |
| 429 | `PORTAL_RATE_LIMITED` | 触发 IP 限流/失败锁定 |
| 502 | `PORTAL_UPSTREAM_ERROR` | 门户不可达或响应格式异常 |

## 配置格式

`WHOTOKEN_CONFIG` 指向目录（扫描 `*.yaml`/`*.yml`）或单文件，本地开发默认 `backend/config/portals.d`；字段：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `name` | 是 | 路由标识，请求体 `portal` 取该值 |
| `enabled` | 是 | false 不纳入清单 |
| `kind` | 否 | 插件类型，缺省 `jeecg`；合法性由注册表动态校验 |
| `base_url` | 是 | 门户后端地址，含 scheme/host/port/上下文路径 |
| `introspect_path` | 视插件 | 验真路径模板，支持 `{token}`/`{thirdType}`/`{tenantId}` |
| `third_type` | 否 | jeecg 缺省 `dataportal` |
| `tenant_id` | 否 | 缺省 `0` |
| `timeout_ms` | 否 | 缺省 5000 |
