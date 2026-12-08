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
调用 whotokend: POST /whotoken/v1/introspect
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

本节是实现说明。页面统一用「默认」/「自定义」呈现配置，使用者不需要关心底层是 YAML 还是 SQLite。单实例详情页里的接口列表属于管理后台新增数据，统一存 SQLite3（`portal_apis` 表），不改变实例配置的双来源合并。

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
6. 调试台用「默认」/「自定义」展示来源，`/whotoken/v1/portals` 返回技术取值 `yaml`/`sqlite`。

### 3.4 实例命名与分类

- `name` 是具体实例名，建议写成「平台族 + 版本 + 特殊配置」，例如 `jeecg-3.8.3-dataportal`、`jeecg-3.8.3-sb2`、`ruoyi-3.9.2-getinfo`；
- `category` 是产品分类标签，例如 `jeecgboot`、`ruoyi`，用于左侧分组和配置清单标签；
- `kind` 仍表示插件类型，例如 `jeecg`、`ruoyi`；
- 多个实例可以共享同一个 `category`，但 `name` 必须能单独说明这个接线是干什么用的。

## 4. 页面方向

调试台分两级页面，配置清单只管实例，接口管理放到单实例详情页。

### 4.1 配置清单页 `/whotoken/`

- 只做实例清单表：实例名 / 显示名、分类标签、处理方式、来源、状态、服务地址；
- 来源在页面上只显示两种：
  - 「默认」（只读）
  - 「自定义」（可编辑）
- 主按钮统一叫「新增」；新增出来的配置可编辑、删除；
- 点击实例名或「进入详情」打开该实例的独立详情页。

### 4.2 单实例详情页 `/whotoken/portals/<name>`

- 独立路径，可刷新、分享、浏览器前进/后退；静态服务对该路径回退到单页入口；
- 左侧是**接口列表**，列出这个实例下的外部接口（验真、身份、组织等），可「新增」、编辑、删除；
- 右侧是选中接口的编辑表单、请求预览、令牌输入与解析结果：
  - 「解析令牌」走 `/whotoken/v1/introspect`，返回归一身份；
  - 「调用所选接口」走调试端点，返回原始响应；
- 顶部展示实例信息，按 `kind` 区分的处理流程折叠展示，不占用接口编辑区；
- 首次进入按实例验真配置生成一条起始接口，删除后不自动重建。

接口清单属于管理后台新增数据，统一存 SQLite3，且**不参与** `/whotoken/v1/introspect` 的验真流程，只用于管理、请求预览和调试调用。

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
- `/whotoken/v1/portals` 增加 `source` 字段；
- 配置清单页与单实例详情页拆分，详情页走独立路径；
- 接口列表可新增/编辑/删除，统一存 SQLite3，并支持调试调用；
- `/whotoken/v1/introspect` 能按配置完成验真；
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

## 7. 当前阶段简化方案：写死 portal + 每接口双脚本

> 本节记录「引擎路由分析环节」的简化决定，并已在本仓落地。旧的全局 `aggregate` goja 规则（`plan` / `summarize`）、catalog 与静态兜底路径全部移除，改用下面这套更直白的模型；不推翻已落地的阶段一。当前契约以 [`contract.md`](contract.md) 为准。

### 7.1 动机

- 全局 `plan(request, catalog)` 把实例命中、令牌来源、调用顺序、身份汇总全塞进一条规则，调试和维护成本高；
- 当前实际用法很固定：实例由 URL 上的 `portal=xxx` 直接点名，令牌由约定参数名（如 `jeecgtoken=`）直接带出，不需要「分析」；
- 每个接口真正需要动态的只有两件事：请求怎么组装、返回值怎么加工。把动态能力下沉到接口级就够。

### 7.2 三方角色

- **A（页面嵌入方，如数据门户）**：在 URL 上写死 `portal=<实例名>`，并按约定带上令牌参数，如 `jeecgtoken=<JWT>`。A 不关心 C 怎么调接口。
- **B（go-table1）**：系统总体只配一个 WhoToken 服务地址。收到 A 的请求后把请求镜像原样转给 C，拿回结果列表塞进页面变量池。B 不认识 jeecg / ruoyi，也不跑 JavaScript。
- **C（WhoToken）**：接收 B 的请求镜像，按 `portal` 命中实例，逐个接口执行「请求组装 + 结果处理」两段脚本，把所有接口返回值整理成列表返回给 B。

### 7.3 实例与接口模型

- 每个解析实例有 N 个可配置接口；按模板（jeecg / ruoyi / 其他）带一份默认接口列表；
- **实例命中写死**：请求里的 `portal=xxx` 就是实例名，不再由规则计算；
- 每个接口保留两个动态环节，都用 JS 动态引擎脚本：
  1. **请求环节**：从镜像请求里解析出约定的 token 变量（如 `jeecgtoken=xxxx`），拿到 token 后组装该接口的真实请求；
  2. **结果处理环节**：拿到该接口返回值后按脚本加工，得到想要的结果。
- 所有接口的返回值（经结果处理后）统一做成一个列表返回给 B；B 不解释列表内容，只放进页面变量池。

### 7.4 落地清单

- [x] `portal=xxx` 作为唯一实例路由键，`ResolveRequest` 直接查表，不再有 plan / catalog / 规则选实例；
- [x] 全局 `plan` / `summarize` 删除；职责拆到每条接口的 `request_script`（`build`）与 `response_script`（`handle`），存在 `portal_apis` 表；
- [x] 接口模板：jeecg 3 条、ruoyi 2 条、通用 1 条，均带两段默认脚本；详情页「套用默认模板」可重建；
- [x] `/whotoken/v1/aggregate` 按 `sort_order, id` 顺序逐条同步请求启用接口，失败隔离；`apis` 是顺序结果列表，`identity` 只按结果脚本产出浅合并，不再有递归别名与完整响应兜底；
- [x] 调试台改为 A → B → C 约定展示 + 接口顺序列表 + 三栏编辑器（基础配置 / 请求脚本 / 结果脚本）+ 结果列表与页面变量池预览；
- [x] 新增 `/whotoken/v1/scripts/validate`、模板端点与单接口调试；旧 `/whotoken/v1/rules*`、`/whotoken/v1/aggregate/catalog` 全部移除；
- [ ] B 侧只增加「WhoToken 服务地址」一个系统配置；请求镜像转发与页面变量池注入在 go-table1 侧另行推进；
- [ ] 契约已在 `docs/contract.md` 定稿，待发版后由宿主升级消费。

## 8. 与现有契约的关系

已发布的 `v0.1.1` 仍包含 Bearer 鉴权；本工作区代码已经是工具化形态。

WhoToken 侧落地后已同步更新：

- `docs/contract.md`
- `README.md`
- `client` 类型（新增来源与配置字段；`Token` 仅保留兼容）

新版本尚未 push/tag。go-table1 侧接入与页面变量注入是下一步工作。
