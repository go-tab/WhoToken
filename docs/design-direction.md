# WhoToken 设计方向

> 本文记录工具化阶段的方向。WhoToken 侧阶段一已落地，当前契约以 [`contract.md`](contract.md) 为准。
> go-table1 的页面变量注入另行推进；新版本尚未 push/tag。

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

本节是实现说明。页面统一用「默认」/「自定义」呈现配置，使用者不需要关心底层是 YAML 还是 SQLite。

配置不是二选一，而是两套来源同时存在：

### 3.1 默认配置（YAML demo）

- 兼容现有 `backend/config/portals.d/*.yaml`；
- 作为默认底座，保证仓库检出后能单独跑起来；
- 至少有可展示的 demo 平台配置，让页面能看到平台菜单、请求预览和处理流程；
- demo 不保证上游 jeecgboot 服务一定可达，只保证 WhoToken 自身能启动、配置可见。

实现上标记为 `source = yaml`，页面显示「默认」。

### 3.2 自定义配置（SQLite）

- 自定义配置存在 SQLite 数据库中，由页面「新增」创建；
- 可以有更多平台实例、更多配置记录；
- 不替换默认配置，不要求 YAML 迁走；
- 页面里可以直接新增、修改、删除、启用/停用这些配置。

实现上标记为 `source = sqlite`，页面显示「自定义」。

### 3.3 合并规则（方向）

运行时把 YAML 与 SQLite 都加载进配置表：

1. YAML 先加载，提供默认 demo；
2. 同名 YAML 由后加载文件覆盖前加载文件，避免 `example.yaml` 与 `*.local.yaml` 重复列出；
3. SQLite 后加载，提供用户配置；
4. `name` 是运行时路由键，最终生效的配置里 `name` 唯一；
5. 同名 SQLite 配置最终覆盖 YAML，并标记 `source=sqlite`；
6. 调试台用「默认」/「自定义」展示来源，`/v1/portals` 返回技术取值 `yaml`/`sqlite`。

### 3.4 实例命名与分类

- `name` 是具体实例名，建议写成「平台族 + 版本 + 特殊配置」，例如 `jeecg-3.8.3-dataportal`、`jeecg-3.8.3-sb2`、`ruoyi-3.9.2-getinfo`；
- `category` 是产品分类标签，例如 `jeecgboot`、`ruoyi`，用于左侧分组和配置清单标签；
- `kind` 仍表示插件类型，例如 `jeecg`、`ruoyi`；
- 多个实例可以共享同一个 `category`，但 `name` 必须能单独说明这个接线是干什么用的。

## 4. 页面方向

WhoToken 自己的调试台继续承担“配置与接线调试”的角色：

- 左侧平台菜单按 `category` 分组，组内按具体实例名列出；
- 每条配置标记处理方式与来源，来源在页面上只显示两种：
  - 「默认」（只读）
  - 「自定义」（可编辑）
- 右侧顶部提供配置清单表，列出实例名、显示名、分类标签、处理方式、来源、状态和服务地址；
- 主按钮统一叫「新增」；新增出来的配置可编辑、删除；
- 默认配置只读，避免默认配置被页面误改；
- 选中实例后展示：
  - 服务地址；
  - 验真路径；
  - 请求预览；
  - 按 `kind` 区分的处理流程；
  - token 输入；
  - 验真结果。

这样既保留“开箱即用”的默认配置，又支持用户通过「新增」管理自己的多个配置实例。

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

### 阶段一：先打通（WhoToken 侧已完成）

- 去掉自身鉴权，`WHOTOKEN_TOKEN` 不再使用；
- 默认配置（YAML demo）保留；
- 自定义配置表建立（SQLite）；
- 页面「新增」能新增/编辑/删除自定义配置；
- `/v1/portals` 增加 `source` 字段；
- `/v1/introspect` 能按配置完成验真；
- go-table1 侧页面变量注入待实现。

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

已发布的 `v0.1.1` 仍包含 Bearer 鉴权；本工作区代码已经是工具化形态。

WhoToken 侧落地后已同步更新：

- `docs/contract.md`
- `README.md`
- `client` 类型（新增来源与配置字段；`Token` 仅保留兼容）

新版本尚未 push/tag。go-table1 侧接入与页面变量注入是下一步工作。
