# JeecgBoot 3.8.3（Shiro 版）外部接口登记清单

> 面向 WhoToken 单实例详情页「接口列表」的登记参考。依据本地 `external/jeecgboot-3.8.3-sb2` 检出（JeecgBoot 3.8.3、Spring Boot 2、Shiro）核实；下文源码引用均为该上游仓内的相对路径。
>
> 本文件只是参考资料：不参与 `/v1/introspect`，不改动默认 YAML 配置，也不改变验真逻辑。

## 1. 前提

| 项 | 值 |
| --- | --- |
| 服务上下文 | `context-path: /jeecg-boot`（`jeecg-system-start/src/main/resources/application-dev.yml:10`），本地默认 `http://127.0.0.1:8080/jeecg-boot` |
| 实例 `base_url` | 填到 `/jeecg-boot` 这一层；登记的 `path` 只写 `/sys/...` 相对路径 |
| 实例 `kind` | `jeecg` |
| 实例 `introspect_path` | `/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}` |
| `third_type` / `tenant_id` | `dataportal` / `0` |

这份检出是 **Shiro 版**。官方 `springboot3_sas` 分支的 `POST /oauth2/token`（`grant_type=social`，用 `token` + `thirdType` 换 `userInfo`）在本检出的 Java 源码里没有实现，**不要登记**。

## 2. 先分清：哪些能验真，哪些只能补字段

| | 验真接口 | 其余接口 |
| --- | --- | --- |
| 代表 | `/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}` | `/sys/user/getUserInfo`、`/sys/permission/*`、`/sys/api/*` |
| Shiro 链 | `anon`（`ShiroConfig.java:93`），无需请求头 | `/**` → `jwt`（`ShiroConfig.java:201`），必须带 `X-Access-Token` |
| token 位置 | URL 路径参数 | 请求头 `X-Access-Token`，或 `?token=` |
| 谁校验令牌 | 接口内部 `TokenUtils.verifyToken`（`ThirdLoginController.java:236`） | `JwtFilter` → `ShiroRealm`；接口本身不读 token |
| 返回的是谁 | 只能返回该 token 所属用户 | 权限类返回该 token 所属用户；`/sys/api/*` 按 `username` 参数返回**任意用户** |
| 能否判定 `valid` | **能** | **不能** |

三条结论：

1. **只有验真接口可作为 `valid` 判据**。它虽在 `anon` 白名单，但内部自己校验令牌，且返回身份与令牌绑定；失败返回 `Result.noauth("token验证失败")`。
2. **其余接口只用于补字段**。它们不校验「token 是否属于所查用户」，不能拿 HTTP 200 当作令牌有效；有效令牌的判定条件是 `JWT.decode` 能解出 `username`、用户 `status=1`、且 Redis `prefix_user_token:<token>` 仍存在（`ShiroRealm.java:121-142`）。
3. **`/sys/api/*` 是越权面**：任意一个有效 token 就能按 `username` 查全库用户、角色、部门。可以登记作调试用途，不要用于自动化身份判定。

## 3. 可直接登记的接口定义

说明：

- `introspect`（`GET /sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}`）**已由 `EnsureStarterAPI` 在首次打开详情页时自动写入**，`portal_apis` 有 `UNIQUE(portal_name, name)` 约束，不要再 POST 同名条目；要调整请用 `PUT /v1/portals/{name}/apis/introspect`。它默认带 `valid`、`username`、`realname`、`org_code`、`org_name`、`depart_ids`、`roles` 这些 `targets`，不建议清空。
- 下面数组只含需要新增的条目。`headers_json` 是「字符串化的 JSON 对象」，值里的 `{token}` 由服务端替换为原始 JWT，令牌不进 URL；请求预览里一律打码为 `<JWT>`。
- 所有条目均符合 `apiFromInput` 校验：`name` 为字母/数字/点/下划线/连字符且以字母或数字开头，`method` 在白名单内，`path` 以 `/` 开头且不含 scheme，`headers_json` 的值必须是字符串。
- `purpose` 是自由文本，页面默认提示为「验真 / 身份 / 组织」；这里额外用「权限」「自定义」区分。
- `targets` 只是取值锚点标注，便于页面查看；`/v1/aggregate` 现在按 `sort_order, id` 顺序逐条执行接口，每条接口的 `output` 由它自己的 `response_script` 决定，`identity` 只浅合并这些产出。上面数组没有带脚本，登记后可在详情页补上两段脚本，或直接用「套用默认模板」生成带脚本的接口列表。

把下面数组保存为 `apis.json`：

```json
[
  {
    "name": "user-section-info",
    "display_name": "当前用户摘要（含组织名）",
    "purpose": "身份",
    "targets": ["username", "realname", "org_code", "org_name"],
    "method": "GET",
    "path": "/sys/user/getUserSectionInfoByToken",
    "headers_json": "{\"X-Access-Token\": \"{token}\"}",
    "body_template": "",
    "description": "SysUserController.java:1125。返回 sysUserId、sysUserCode(username)、sysUserName(realname)、sysOrgCode、sysOrgName(部门名)。仅补字段，不用于验真；也可写成 ?token={token}。",
    "enabled": true,
    "sort_order": 10
  },
  {
    "name": "user-info",
    "display_name": "当前用户完整信息",
    "purpose": "身份",
    "targets": ["username", "realname", "org_code", "depart_ids"],
    "method": "GET",
    "path": "/sys/user/getUserInfo",
    "headers_json": "{\"X-Access-Token\": \"{token}\"}",
    "body_template": "",
    "description": "LoginController.java:148（vue3 专用）。返回 userInfo(SysUser，不含 roles) 与 sysAllDictItems。仅补字段，不用于验真。",
    "enabled": true,
    "sort_order": 11
  },
  {
    "name": "permission-menu",
    "display_name": "菜单与按钮权限",
    "purpose": "权限",
    "targets": ["permissions"],
    "method": "GET",
    "path": "/sys/permission/getUserPermissionByToken",
    "headers_json": "{\"X-Access-Token\": \"{token}\"}",
    "body_template": "",
    "description": "SysPermissionController.java:242。名字带 ByToken 但不接收 token 参数，用 getPrincipal() 取当前登录主体；返回 menu、auth、codeList、allAuth、sysSafeMode。只能拿该 token 所属用户的权限。",
    "enabled": true,
    "sort_order": 20
  },
  {
    "name": "permission-code",
    "display_name": "按钮权限码",
    "purpose": "权限",
    "targets": ["permissions"],
    "method": "GET",
    "path": "/sys/permission/getPermCode",
    "headers_json": "{\"X-Access-Token\": \"{token}\"}",
    "body_template": "",
    "description": "SysPermissionController.java:356。同样走 getPrincipal()，返回按钮/表单权限码与全部权限配置。仅补字段，不用于验真。",
    "enabled": true,
    "sort_order": 21
  },
  {
    "name": "position-list",
    "display_name": "岗位目录",
    "purpose": "组织",
    "targets": ["positions"],
    "method": "GET",
    "path": "/sys/position/list",
    "headers_json": "{\"X-Access-Token\": \"{token}\"}",
    "body_template": "",
    "description": "SysPositionController.java:57,80。返回岗位全量目录，与当前用户无关；需要有效 token 过 JwtFilter。仅作组织数据预览。",
    "enabled": true,
    "sort_order": 30
  },
  {
    "name": "depart-tree",
    "display_name": "部门树",
    "purpose": "组织",
    "targets": ["departments"],
    "method": "GET",
    "path": "/sys/sysDepart/queryTreeList",
    "headers_json": "{\"X-Access-Token\": \"{token}\"}",
    "body_template": "",
    "description": "SysDepartController.java:56,105。返回部门树（ids 可选），与当前用户无关；需要有效 token 过 JwtFilter。仅作组织数据预览。",
    "enabled": true,
    "sort_order": 31
  },
  {
    "name": "corp-config",
    "display_name": "第三方应用配置",
    "purpose": "自定义",
    "targets": ["corp_config"],
    "method": "GET",
    "path": "/sys/thirdLogin/get/corpId/clientId?tenantId={tenantId}",
    "headers_json": "{}",
    "body_template": "",
    "description": "ThirdLoginController.java:620。anon 白名单内，不需要 token，用 {tenantId} 占位符取企业 corpId/clientId；用于核对第三方登录配置，不是用户信息接口。",
    "enabled": true,
    "sort_order": 40
  }
]
```

批量导入（端口以 `config/environments/whotoken.<env>.conf` 的 `WHOTOKEN_PORT` 为准，`local` 为 `9009`；实例名可用 `GET /whotoken/v1/portals` 查）：

```bash
BASE=http://127.0.0.1:9009/whotoken
PORTAL=jeecg-3.8.3-dataportal
jq -c '.[]' apis.json | while IFS= read -r api; do
  curl -sS -X POST "$BASE/v1/portals/$PORTAL/apis" \
    -H 'Content-Type: application/json' -d "$api"
  printf '\n'
done
```

重复执行会因 `name` 唯一约束返回 `400`；重跑前先删同名条目，或把 `POST` 改为 `PUT /whotoken/v1/portals/$PORTAL/apis/<name>` 逐条覆盖。也可以直接在详情页按上述字段手工「新增」。

## 4. 依赖 `ctx.prev` 的接口（已支持）

`ctx.prev` 已在 `docs/contract.md` 定稿：脚本可读先前成功接口的 `output`，动态拼出路径与请求体，不必给静态模板加 `{username}` / `{userId}` / `{orgCode}` 占位符；需要覆盖先到先得的字段时，结果脚本用 `_identity` 显式声明。本轮登记的是部门 ID 查询，其余接口按同一方式按需补登记：

| 接口 | 可用 `ctx.prev` 字段 | 备注 |
| --- | --- | --- |
| `GET /sys/api/getDepartIdsByUsername?username=` | `introspect.username` | 本轮登记；响应数组在结果脚本里 join 成逗号串，并用 `_identity.depart_ids` 覆盖 |
| `GET /sys/api/getUserByName?username=`、`/getUserById?id=`、`/getCacheUser?username=`、`/queryUsersByUsernames?usernames=` | `introspect.username` / 上一条查询的 `id` | 身份补字段 |
| `GET /sys/api/getRolesByUsername?username=`、`/getUserRoleSet?username=`、`/getUserPermissionSet?userId=` | `introspect.username` / 上一条查询的 `userId` | 补 `roles`；需用 `_identity.roles` 覆盖 |
| `GET /sys/api/getDepartNamesByUsername?username=`、`/queryDepartsByOrgcodes?orgCodes=` | `introspect.username` / `introspect.org_code` | 组织补字段 |
| `PUT /sys/selectDepart` | `introspect.org_code` / `introspect.username` | `loginTenantId` 仍按现场配置填写 |
| `GET /sys/cas/client/validateLogin?ticket=&service=` | 无 | 入参是 CAS ticket，不是门户 token，不适用 `ctx.prev` |
| `/sys/thirdLogin/user/create`、`/user/checkPassword`、`/bindingThirdPhone`、`/registerBindThirdAccount` | 无 | 入参是 `operateCode` / 短信验证码 / 账号密码，不适用 `ctx.prev` |
| `POST /openapi/call/{path}` | 无 | 入参是 `appkey` 请求头，且路径由网关动态代理，不适用 `ctx.prev` |

## 5. 返回字段与归一身份的对应

`/v1/introspect` 目前只解析验真接口的 `result.userInfo`（`backend/internal/portal/jeecg.go:34-47`）：

| `Identity` 字段 | 当前来源 | 能否补齐 |
| --- | --- | --- |
| `username` | `userInfo.username` | 已够 |
| `realname` | `userInfo.realname` | 已够 |
| `org_code` | `userInfo.orgCode` | 已够；`user-section-info` 另有 `sysOrgName` 可补部门名 |
| `depart_ids` | `userInfo.departIds`（`SysUser.java:181`，有该字段） | 已够；按用户精确查可登记 `/sys/api/getDepartIdsByUsername`，并用 `_identity.depart_ids` 覆盖为逗号串（见第 4 节） |
| `roles` | **恒为空**：`SysUser` 实体没有 `roles` 字段 | 可按第 4 节方式登记 `/sys/api/getRolesByUsername`，并用 `_identity.roles` 覆盖 |
| 多租户 | 验真响应还有 `tenantList`，当前未读取 | 需改 `jeecgProvider` 解析逻辑 |

## 6. 安全边界

- 接口清单**不参与** `/v1/introspect`，但会按 `sort_order, id` 顺序参与 `/v1/aggregate`；请求脚本可以动态拼路径（例如按上一条结果补 `username`），Go 仍只允许相对路径与受控 HTTP。
- 调试请求由 WhoToken 服务端发出，目标地址按「脚本 `base_url` → 接口登记 `base_url` → 实例 `base_url`」取生效 host 再加实际 `path` 拼出；接口登记的 host 覆盖必须是 `http/https` 地址，仍不接受请求体传任意绝对地址；请求预览中的令牌打码为 `<JWT>`，服务端日志只记令牌指纹。
- `GET /sys/online/list`（`SysUserOnlineController.java:36,51`）会把**所有在线用户连同各自明文 token** 一起返回，虽然能登记但**不建议默认启用**，故未放入第 3 节数组。
- WhoToken 当前是内部工具模式、只监听回环地址；这些上游接口涉及用户目录数据，勿对公网开放。
