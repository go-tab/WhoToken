# WhoToken 设计方向（草案）

> 本文记录下一阶段的方向，不替代当前已发布的 [`contract.md`](contract.md)。  
> 具体接口和字段在真正落地、发版前再同步更新契约与 README。

## 1. 定位

WhoToken 先作为一个**内部工具**存在，只做一件事：

```text
外部门户 token → 平台插件验真 → 归一身份 → 交给宿主当页面变量用
```

它不做：

- 不做自身登录、鉴权、用户体系；
- 不做 go-table1 的用户映射、管理员映射、权限映射；
- 不预判 jeecgboot 能提供哪些字段；
- 不替宿主决定页面怎么用身份信息。

因此下一阶段要去掉 `WHOTOKEN_TOKEN` 这套自身鉴权：

- 服务不再要求 Bearer token；
- 页面不再填“服务 Bearer Token”；
- 服务默认仍只监听回环地址，避免裸奔到内网/公网。

如果以后真的要做企业级共享服务，再把鉴权作为独立阶段加回来。

## 2. 与 go-table1 的关系

go-table1 不关心 jeecgboot 的验真细节，只拿结果：

```text
go-table1 页面变量 auth.platform = jeecgboot
  ↓
go-table1 服务端取 token
  ↓
调用 whotokend: POST /v1/introspect
  ↓
whotokend 按 kind=jeecg 走插件
  ↓
请求 jeecgboot 验真接口
  ↓
返回归一身份 Identity
  ↓
go-table1 把 Identity 投影成只读页面变量 $auth.*
```

go-table1 拿到数据后直接放进页面变量使用，比如 SQL、组件表达式、页面参数。  
`$auth.*` 是受保护的系统变量，由服务端注入，页面作者只能引用，不能伪造。

## 3. 配置来源：YAML + SQLite 并存

配置不是二选一，而是两套来源同时存在：

### 3.1 YAML：默认 demo 配置

- 兼容现有 `backend/config/portals.d/*.yaml`；
- 作为默认底座，保证仓库检出后能单独跑起来；
- 至少有可展示的 demo 平台配置，让页面能看到平台菜单、请求预览和处理流程；
- demo 不保证上游 jeecgboot 服务一定可达，只保证 WhoToken 自身能启动、配置可见。

YAML 配置的来源标记为：

```text
source = yaml
```

### 3.2 SQLite：额外可编辑配置

- 新增 SQLite 数据库，作为用户通过页面增删改查的配置源；
- SQLite 可以有更多平台实例、更多配置记录；
- 不替换 YAML，不要求 YAML 迁走；
- 页面里可以直接新增、修改、删除、启用/停用这些配置。

SQLite 配置的来源标记为：

```text
source = sqlite
```

### 3.3 合并规则（方向）

启动时把 YAML 与 SQLite 都加载进运行时配置表：

1. YAML 先加载，提供默认 demo；
2. SQLite 后加载，提供用户配置；
3. `name` 是运行时路由键，最终生效的配置里 `name` 唯一；
4. 同名时优先使用 SQLite 配置，并标记 `source=sqlite`；
5. 页面菜单和 `/v1/portals` 展示来源，让用户一眼看出这条配置来自哪里。

后续如果发现同名冲突需要更严格，可以改成启动报错；现阶段先以 SQLite 覆盖 YAML 为准，保证可编辑配置能直接生效。

## 4. 页面方向

WhoToken 自己的调试台继续承担“配置与接线调试”的角色：

- 左侧平台菜单显示所有生效配置，并按来源区分：
  - `yaml`
  - `sqlite`
- 页面可以新增/编辑/删除 SQLite 配置；
- YAML demo 只读，避免默认配置被页面误改；
- 右侧展示：
  - 服务地址；
  - 验真路径；
  - 请求预览；
  - 按 `kind` 区分的处理流程；
  - token 输入；
  - 验真结果。

这样既保留“开箱即用”的默认 demo，又支持用户通过页面管理自己的多个配置实例。

## 5. 字段方向

WhoToken 能拿到什么字段，取决于：

- jeecgboot 插件怎么实现；
- 外部门户 side 怎么配置；
- 对方接口实际返回什么。

所以不预先假设字段全集。

方向是：

- 稳定核心字段先保留：`valid`、`username`、`realname`、`org_code`、`org_name`、`depart_ids`、`roles`、`reason`；
- 未知字段通过扩展字段逐步接住；
- 后续适配中发现一个字段，再补一个字段；
- go-table1 只负责把拿到的字段投影成 `$auth.*` 页面变量。

这是一个逐步适配的过程，不追求一次性把 jeecgboot 的所有可能字段建模完整。

## 6. 分阶段实施

### 阶段一：先打通

- 去掉自身鉴权，`WHOTOKEN_TOKEN` 不再使用；
- YAML demo 保留；
- SQLite 配置表建立；
- 页面能 CRUD SQLite 配置；
- `/v1/portals` 增加 `source` 字段；
- `/v1/introspect` 能按配置完成验真；
- go-table1 能拿到结果并注入页面变量。

### 阶段二：逐步适配字段

- 对接更多 jeecgboot 配置差异；
- 增加更多平台 `kind`；
- 扩展字段逐步进入页面变量；
- 完善调试台的字段展示和请求预览。

### 阶段三：企业级能力（以后再说）

- 服务鉴权；
- 多调用方 token；
- 审计；
- 限流；
- 权限边界。

这些不是当前阶段目标。

## 7. 与现有契约的关系

当前 `contract.md` 描述的是已发布的 `v0.1.1` 形态，仍然包含 Bearer 鉴权。

本文描述的是下一阶段方向：

- 去掉自身鉴权；
- 增加 SQLite 配置源；
- 增加 `source` 标记；
- 页面承担配置管理。

这些改动真正落地后，再统一更新：

- `docs/contract.md`
- `README.md`
- client 类型（如有字段变化）
- 版本号

在那之前，本文只作为方向稿，不代表当前公开版本契约。
