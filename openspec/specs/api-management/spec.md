# api-management Specification

## Purpose

API 管理维护后台接口元数据，用于接口分组、启停、权限码绑定、路由同步、动态接口权限校验、菜单按钮联动和后续审计策略扩展。它不动态生成 Gin 路由，真实接口仍由代码注册。

## Requirements

### Requirement: API 元数据 CRUD
系统 SHALL 允许管理员创建、查询、修改和删除 API 元数据记录，并 SHALL 在返回列表、详情和同步预览时提供非持久化 Route Catalog 匹配状态及只读期望访问策略。

- API Metadata 不创建、替换或注册 Gin 路由。
- `method + path` 继续保持唯一并按现有规则规范化。
- 展示名称、分组、权限码、备注、排序、启用状态、认证标记和审计标记继续遵循现有 CRUD 契约；权限码变化仍由现有 Navigation Coordinator 原子联动；显式将 `permission_code` 清空为 `""` 时，若该 API 存在 `menu_apis` 绑定则拒绝冲突，无绑定时 SHALL NOT 对 `NeedAuth=1` 强制派生回非空权限码。
- `route_state` SHALL 由当前 Route Catalog Snapshot 计算，不写入数据库；允许值为 `matched`、`metadata_only`、`catalog_only` 和 `access_mismatch`。`catalog_only` 只出现在同步预览或同步结果中。
- 当 API Metadata 命中当前 Route Catalog 路由时，列表与详情响应 SHALL 同时返回只读非持久化字段 `expected_need_auth` 与 `expected_permission_code`（对应当前 Catalog 静态访问等级与默认权限码）；当记录为 `metadata_only` 时省略这两个字段。
- Route Catalog 的静态 Access Level 仍是最低认证要求，Metadata 不能把 Authenticated 或 PermissionControlled 路由降级为匿名。
- API 权限、状态、删除、同步、权限同步、Catalog 对齐、废弃批量清理和按钮生成等高影响写入 SHALL 遵循 `menu-api-impact-preview` 的 fingerprint 约束；普通展示字段更新可以保持现有直接写入语义。

#### Scenario: 查询 API 列表
- **WHEN** 管理员调用 `GET /api/admin/apis`
- **THEN** 系统分页返回 API 元数据列表
- **AND** 支持按关键词、分组、HTTP 方法、状态、认证标记、审计标记和 `route_state` 筛选
- **AND** 命中 Route Catalog 的记录附带只读 `expected_need_auth` 与 `expected_permission_code`

#### Scenario: 查询 API 详情
- **WHEN** 管理员调用 `GET /api/admin/apis/:id`
- **THEN** 系统返回指定 API 元数据详情及非持久化 `route_state`
- **AND** 命中 Route Catalog 时返回只读 `expected_need_auth` 与 `expected_permission_code`，`metadata_only` 时省略
- **AND** API 不存在时系统拒绝请求

#### Scenario: 查询匹配 API
- **WHEN** API Metadata 的规范化 Method/Path 与当前 Route Catalog 路由一致，且 `need_auth` 与 `permission_code` 与 Catalog 期望值完全一致
- **THEN** 列表和详情返回 `route_state=matched` 及对应 `expected_need_auth`、`expected_permission_code`
- **AND** 不修改 API Metadata 存储

#### Scenario: 查询漂移 API
- **WHEN** API Metadata 存在但 Route Catalog 没有对应 Method/Path
- **THEN** 列表和详情返回 `route_state=metadata_only`，并省略 `expected_need_auth` 与 `expected_permission_code`
- **AND** 系统不因该记录注册新 Gin 路由

#### Scenario: 静态访问等级或默认权限码漂移
- **WHEN** Metadata 的 `need_auth` 或 `permission_code` 与 Route Catalog 期望值不一致
- **THEN** 返回 `route_state=access_mismatch`，并同时返回 Catalog 期望的 `expected_need_auth` 与 `expected_permission_code`
- **AND** 运行时继续执行静态最低认证要求
- **AND** 系统不把数据库配置解释为匿名路由授权

#### Scenario: 创建 API 元数据
- **WHEN** 管理员提交名称、HTTP 方法和路径
- **THEN** 系统创建 API 元数据
- **AND** `method + path` SHALL 唯一
- **AND** 系统规范化 HTTP 方法和路径

#### Scenario: 修改 API 元数据
- **WHEN** 管理员修改 API 名称、方法、路径、分组、权限码、状态或开关字段
- **THEN** 系统应用提交的字段
- **AND** 如果方法或路径变更后与其他 API 冲突，系统拒绝请求
- **AND** 若显式提交空 `permission_code` 且不存在菜单绑定，系统保留空权限码而不再强制派生；若存在菜单绑定则返回冲突

#### Scenario: API 元数据路径偏离真实路由
- **WHEN** 管理员把 PermissionControlled API 元数据的 Method 或 Path 修改为不再匹配 Route Catalog 真实路由
- **THEN** 真实路由 SHALL 按 API 未配置的现有安全语义拒绝访问
- **AND** 后续路由同步 SHALL 能够为真实 Method 和 Path 重新创建 API 元数据记录

#### Scenario: 修改已绑定菜单的 API 权限码
- **WHEN** 管理员修改已经通过 `menu_apis` 绑定菜单的 API 权限码
- **THEN** 系统 SHALL 在同一数据库事务中同步更新关联菜单和同一菜单绑定的其他 API 权限码
- **AND** 系统 SHALL 确保权限表存在新权限码
- **AND** 新权限码已存在时系统 SHALL 合并并去重旧权限对应的角色授权
- **AND** 旧权限 SHALL 仅在不再被菜单、API 或角色引用时清理
- **AND** 系统 SHALL 在同一事务中使变更前后受影响用户的旧 token 失效

#### Scenario: 修改已绑定 API 权限码失败
- **WHEN** API、菜单、权限、角色授权或 token 版本任一步写入失败
- **THEN** 系统 SHALL 回滚本次权限码变更的全部数据库写入
- **AND** API、菜单、权限、角色授权和用户 token 版本 SHALL 保持事务开始前状态

#### Scenario: 删除单条 API 元数据
- **WHEN** 管理员提交当前 fingerprint 调用 `DELETE /api/admin/apis/:id` 删除单条 API Metadata
- **THEN** 系统在同一数据库事务内解除该 API 自身的 `menu_apis` 关联、硬删除该 API 记录、递增受影响用户授权版本并清理不再被引用的派生权限
- **AND** 不删除或改变 Route Catalog/Gin 路由
- **AND** 当 fingerprint 已过期或任一步骤失败时，系统返回冲突/错误并回滚全部写入

### Requirement: API 辅助选项
系统 SHALL 提供 API 管理页面所需的辅助选项。

#### Scenario: 查询 API 分组列表
- **WHEN** 管理员调用 `GET /api/admin/api-groups`
- **THEN** 系统返回当前 API 元数据中的分组列表
- **AND** 每个分组包含 API 数量

#### Scenario: 查询 HTTP 方法列表
- **WHEN** 管理员调用 `GET /api/admin/api-methods`
- **THEN** 系统返回支持的 HTTP 方法选项

### Requirement: 自动化 API 文档
系统 SHALL 根据 Route Catalog 的已校验路由描述、公开错误定义和必要的 API Metadata Snapshot 生成 OpenAPI 文档，而不是扫描 Gin Engine。

#### Scenario: 访问 Swagger UI 页面
- **WHEN** `api_docs.enabled = true`
- **AND** 用户访问 `GET /docs`
- **THEN** 系统返回 Swagger UI 页面
- **AND** 成功 HTML SHALL NOT 使用业务 JSON 信封包装

#### Scenario: 获取 OpenAPI JSON
- **WHEN** `api_docs.enabled = true`
- **AND** 用户访问 `GET /docs/openapi.json`
- **THEN** 系统返回未包装的 OpenAPI 3.0 JSON
- **AND** 文档包含 `/api/` 前缀下的业务接口
- **AND** 文档结合 Route Catalog 与 `apis` 表元数据生成接口标题、分组、描述和认证要求
- **AND** 对已配置 DTO 映射的 JSON 请求接口生成请求体 Schema
- **AND** 上传接口生成 `multipart/form-data` 文件字段
- **AND** JSON 成功响应 SHALL 描述固定四字段成功信封
- **AND** JSON 错误响应 SHALL 按状态描述固定四字段错误信封
- **AND** 每个错误状态 SHALL 枚举该路由允许的顶层 `error_code`
- **AND** HTTP 422 字段校验响应 SHALL 枚举允许的字段级 `error_code` 并描述 `data.fields`
- **AND** 文档 SHALL 包含 App 根据 Access Level 组合的认证和权限中间件错误
- **AND** 二进制、头像和其他原生成功响应 SHALL 保留对应 Content-Type 和原生 Schema
- **AND** API Doc SHALL NOT 扫描 Gin Engine 或查询全局数据库状态

#### Scenario: OpenAPI 生成失败
- **WHEN** `GET /docs/openapi.json` 在成功文档提交前无法生成文档
- **THEN** 系统返回 HTTP 500 四字段 JSON 错误信封
- **AND** `error_code` SHALL 为稳定技术错误码 `HTTP_INTERNAL_ERROR`
- **AND** 响应 SHALL NOT 包含内部 Metadata、数据库或生成器错误

#### Scenario: 关闭自动化 API 文档
- **WHEN** `api_docs.enabled = false`
- **THEN** 系统不注册 `/docs` 和 `/docs/openapi.json` 路由

### Requirement: API 路由同步
系统 SHALL 从当前 Route Catalog Snapshot 同步 API Metadata，并 SHALL 支持先预览后提交。

- 同步 SHALL NOT 扫描 Gin Engine。
- 已存在的 Method/Path SHALL 保留管理员维护的展示和运行时策略字段，不被 Catalog 默认值静默覆盖；策略漂移统一由 `access_mismatch` 诊断与 `POST /api/admin/apis/align` 显式对齐处理。
- Catalog 中存在而 Metadata 缺失的路由在预览中标记为 `catalog_only`；Metadata 存在而 Catalog 缺失的记录标记为 `metadata_only`，常规路由同步 SHALL NOT 自动删除 `metadata_only` 记录。
- 正式同步 SHALL 使用同步预览返回的 fingerprint；事实变化时返回 `API_META_CONFLICT`，不部分提交。
- 同步的全部 API Metadata、权限码、菜单传播、角色授权和适用用户版本仍按既有最外层事务提交或回滚。

#### Scenario: 预览 API 路由同步
- **WHEN** 管理员请求 API 路由同步预览
- **THEN** 系统返回待创建、跳过、恢复和漂移项摘要及 fingerprint
- **AND** 不创建 API Metadata、权限或授权版本

#### Scenario: 提交 API 路由同步
- **WHEN** 管理员提交未过期的同步 fingerprint
- **THEN** 系统创建或恢复应同步的 Metadata
- **AND** 保留已有管理员策略字段
- **AND** 返回最终提交的新增记录和数量

#### Scenario: 提交陈旧同步 fingerprint
- **WHEN** Route Catalog 或 API Metadata 在预览后发生变化
- **THEN** 系统返回 `API_META_CONFLICT`
- **AND** 不返回部分成功统计
- **AND** 不留下前项新增记录或版本提升

#### Scenario: 同步已声明 API 路由
- **WHEN** 管理员调用 `POST /api/admin/apis/sync`
- **THEN** 系统读取 Route Catalog 中已校验的 Route Descriptor
- **AND** 只处理 `/api/` 前缀下的路由
- **AND** 对已存在的 `method + path` 跳过创建且不静默覆盖既有字段
- **AND** 为需要权限控制的接口生成默认权限码
- **AND** 对 Public 与 Authenticated 路由不生成 Permission Code
- **AND** 对从 Public Route Descriptor 新建的 API Metadata SHALL 持久化 `need_auth = 0`
- **AND** 对从 Authenticated 或 PermissionControlled Route Descriptor 新建的 API Metadata SHALL 持久化 `need_auth = 1`
- **AND** 同步流程 SHALL NOT 扫描 Gin Engine 发现路由

#### Scenario: Public 新 Metadata 写入失败
- **WHEN** 系统创建 Public Route Descriptor 对应的 API Metadata
- **AND** 显式持久化 `need_auth = 0` 失败
- **THEN** 系统 SHALL 回滚该条 API Metadata 的创建
- **AND** 同步 SHALL 返回既有安全同步错误
- **AND** 系统 SHALL NOT 留下 `need_auth = 1` 的半成品 Public Metadata

#### Scenario: 同步已存在 API 元数据
- **WHEN** Route Catalog 的 Method 和 Path 已存在对应 API 元数据
- **THEN** 系统 SHALL 保留管理员维护的展示和运行时策略字段
- **AND** 系统 SHALL NOT 因 Catalog 默认值覆盖现有管理员配置

#### Scenario: 同步软删除 API 元数据
- **WHEN** Route Catalog 的 Method 和 Path 只存在软删除 API 元数据
- **THEN** 系统 SHALL 按现有同步规则恢复该记录
- **AND** 系统 SHALL 保持 `method + path` 唯一
- **AND** 系统 SHALL 保留该记录的运行时策略字段

### Requirement: API 权限同步
系统 SHALL 基于当前 Route Catalog Snapshot 将受控 API 元数据中的权限码同步到权限表，并在同一事务中清理 `Public` / `Authenticated` 路由上历史上被误写的污染权限码。

一次管理端 API 权限同步请求的全部数据库写入 SHALL 在一个最外层事务内提交或回滚，包括 API 权限码补齐/清空、权限表创建/回收、授权关系和全部适用用户版本；正常 skip 不是失败。响应统计 SHALL 仅反映最终成功提交的 attempt，不得报告已回滚的部分完成结果。

- 同步 SHALL 读取当前 Route Catalog Snapshot，仅对 `PermissionControlled` 路由补齐空 `permission_code`（优先 `DefaultPermissionCode`，缺失时派生）并确保权限表记录存在；`PermissionControlled` 路由已有非空权限码时保留其既有码并确保权限记录存在（默认码漂移交由 `align` 显式对齐）。
- 同步 SHALL 跳过 `metadata_only` 记录，SHALL NOT 为已废弃路由创建权限记录或修改其权限码。
- 同步 SHALL 对 `Public` / `Authenticated` 路由中历史上被误写入非空 `permission_code` 的记录执行清理：
  - 若目标记录无 `menu_apis` 绑定，清空其 `permission_code` 为 `""`（不修改 `need_auth`），并回收不再被任何菜单、API 或非受保护角色引用的孤立权限行（允许连同仅剩受保护 `admin` 角色的自动挂载关联一并删除）；
  - 若目标记录存在 `menu_apis` 绑定，不自动解绑、不向菜单传播空码，在预览与结果中列明阻塞项并跳过该记录。
- 响应 `created` 覆盖协调内部实际新建且在本 attempt 提交时仍保留的权限（恢复既有记录不计新建）；`updated_api` 沿用现有补齐空权限码项计数；响应同时可返回 `cleared_api`、`reclaimed_permissions` 与 `blocked` 摘要。

#### Scenario: 同步受控 API 权限码并跳过 Authenticated、Public 与 metadata_only
- **WHEN** 管理员调用 `POST /api/admin/apis/sync-permissions`
- **THEN** 系统仅为 Route Catalog 中 `PermissionControlled` 的接口补齐空权限码并确保权限表记录存在
- **AND** 跳过 `metadata_only` 记录与 `permission_code` 本已为空的 `Public` / `Authenticated` 路由
- **AND** 不再为仅需登录的 `Authenticated` 路由写入派生权限码

#### Scenario: 权限同步顺带清理历史污染的非受控接口权限码与 admin 孤立权限
- **WHEN** 数据库中某 `Authenticated` 或 `Public` 路由残留历史上被误写的非空 `permission_code`，且该 API 无 `menu_apis` 绑定
- **THEN** 预览列出待清空项，提交后系统在同一事务中将该 API 的 `permission_code` 清空为 `""`（不修改 `need_auth`）
- **AND** 若该旧权限码不再被任何菜单、API 或非受保护角色引用（即便已被启动 Seed 自动授予受保护 `admin` 角色），系统删除该权限行及 `admin` 关联并递增受影响用户授权版本
- **AND** 若该旧权限码仍被某非受保护自定义角色引用，系统仅清空 API 字段并保留该权限行

#### Scenario: 历史污染接口存在菜单绑定时跳过并列明阻塞
- **WHEN** 某残留污染权限码的 `Authenticated` 或 `Public` 路由存在 `menu_apis` 绑定
- **THEN** 预览将该接口归入阻塞项并列出关联菜单，提交跳过该接口且不修改菜单绑定或菜单权限码
- **AND** 若本次不存在任何可补齐或可清理项且存在阻塞项，提交返回 `API_META_CONFLICT`

#### Scenario: 第二项失败回滚第一项
- **WHEN** 同一请求的前项已在事务内写入，后项 API/权限/授权关系/用户版本发生失败
- **THEN** 系统 SHALL 回滚本请求全部写入并返回既有安全错误
- **AND** 不得留下前项新权限码、清码结果或版本提升，也不得返回部分成功统计

#### Scenario: 正常 skip 与重复同步幂等
- **WHEN** 请求同时包含无需处理的路由及需创建或清理权限的 API，或在已完成同步后重复执行且无阻塞项
- **THEN** 系统 SHALL 按现行规则跳过无需变更项并原子提交适用写入
- **AND** 重复执行无变更且无阻塞项时返回零计数且不改变既有事实

#### Scenario: 成功 attempt 统计不重复
- **WHEN** 既有 Runner 按其既有策略回滚某 attempt 并重试后提交
- **THEN** 系统 SHALL 仅返回已提交 attempt 的创建、补齐、清理与回收统计，不累加已回滚 attempt

#### Scenario: 同用户多项 API 联动保留逐项触发
- **WHEN** 同次权限同步的两项实际 API 联动均按现行规则影响同一用户
- **THEN** 系统 SHALL 保留该用户两次适用版本提升，不改为请求级一次
- **AND** 任一后项失败仍回滚包括前次版本提升在内的全部本请求写入

### Requirement: API 按 Route Catalog 显式对齐
系统 SHALL 提供受影响预览与 fingerprint 保护的显式对齐接口 `POST /api/admin/apis/align`（默认权限码 `admin.apis.align.post`），支持单条与批量将 `access_mismatch` 的 API Metadata 的 `need_auth` 与 `permission_code` 原子对齐到当前 Route Catalog 期望值，同时保持常规路由同步与启动 Seed 不静默覆盖已有活跃记录。

- 传入 `api_ids` 时按指定 ID 集合对齐（用于详情页单条对齐或定向对齐）；省略或传空 `api_ids` 时自动选取当前全部 `access_mismatch` 记录批量对齐。
- 对齐到 `PermissionControlled`（期望非空 `permission_code`）时，SHALL 沿用现有权限码联动规则：确保目标权限存在、合并旧权限角色授权、同步关联菜单及同菜单其他 API 的权限码、递增受影响用户授权版本，并回收不再被菜单、API 或非受保护角色引用的孤立旧权限。
- 对齐到 `Public` 或 `Authenticated`（期望 `permission_code = ""`）时，SHALL 禁止向菜单传播空权限码且 SHALL NOT 自动解除 `menu_apis` 绑定：
  - 单条定向对齐若存在 `menu_apis` 绑定，预览 SHALL 标记阻塞并禁止提交（列出关联菜单），直接提交 SHALL 返回 `API_META_CONFLICT`；
  - 批量对齐预览 SHALL 将候选拆分为可执行项与被菜单绑定阻塞项（列明关联菜单），提交仅对齐无阻塞项；可执行项为空时 SHALL 禁止提交并返回 `API_META_CONFLICT`。
- 回收因对齐而被清空或替换的旧权限时，若该权限已不再被任何菜单、API 或非受保护角色引用（仅剩系统兜底受保护 `admin` 角色自动挂载或无角色引用），系统 SHALL 连同 `admin` 的该条角色权限关联一并回收删除并递增受影响用户授权版本；若仍被任何非受保护角色引用，SHALL 保留该权限记录。

#### Scenario: 单条对齐 NeedAuth 或权限码漂移
- **WHEN** 管理员对某条 `access_mismatch` 且无菜单绑定阻塞的 API 先请求 `operation="align"` 影响预览，再提交当前 fingerprint 调用 `POST /api/admin/apis/align`
- **THEN** 系统在单事务内将该 API 的 `need_auth` 与 `permission_code` 更新为当前 Route Catalog 期望值
- **AND** 更新后查询该 API 返回 `route_state=matched`
- **AND** 系统同步完成权限确保、角色授权合并/清理及受影响用户授权版本递增

#### Scenario: 单条对齐到 Public 或 Authenticated 遇菜单绑定被拦截
- **WHEN** 管理员尝试将已绑定 `menu_apis` 的接口对齐到 `Public` 或 `Authenticated`（期望 `permission_code=""`）
- **THEN** 预览 SHALL 在阻塞列表中返回关联菜单 ID 与名称，并标记冲突禁止提交
- **AND** 若客户端直接提交或并发新增绑定后提交，系统 SHALL 返回 `API_META_CONFLICT` 且不修改 API、菜单、权限或授权版本

#### Scenario: 批量对齐区分可执行项与阻塞项
- **WHEN** 当前存在多条 `access_mismatch` 接口，其中部分无菜单绑定且部分因目标为空权限码被 `menu_apis` 绑定阻塞
- **THEN** 预览 SHALL 分别返回可执行项与阻塞项（含关联菜单）
- **AND** 管理员确认提交后，系统 SHALL 仅在单事务内对齐全部可执行项并跳过阻塞项
- **AND** 若可执行项为空，提交 SHALL 返回 `API_META_CONFLICT` 且不产生写入

#### Scenario: 指定不存在或 metadata_only 的 API 对齐被拒绝
- **WHEN** 管理员在 `align` 请求中指定不存在的 API ID 或 `route_state=metadata_only` 的 API ID
- **THEN** 不存在时系统返回 `API_META_NOT_FOUND`
- **AND** 属于 `metadata_only` 时系统返回 `API_META_CONFLICT`

### Requirement: 废弃 API 元数据批量清理
系统 SHALL 提供受影响预览与 fingerprint 保护的批量清理接口 `POST /api/admin/apis/prune-metadata-only`（默认权限码 `admin.apis.prune-metadata-only.post`），用于将已从 Route Catalog 移除且无菜单绑定的 `metadata_only` API Metadata 在单事务内批量硬删除并回收孤立权限；启动 Seed 与常规路由同步仍 SHALL NOT 自动删除数据库记录。

- 预览 SHALL 扫描当前全部 `metadata_only` 记录，并显式拆分为可直接清理项（无 `menu_apis` 绑定）与被菜单绑定阻塞项（列明关联菜单 ID 与名称）。
- 批量清理 SHALL NOT 自动解除任何 `menu_apis` 绑定。
- 提交阶段 SHALL 在持有确定性事务锁后复检目标集合仍属于 `metadata_only` 且仍无菜单绑定并校验 fingerprint；可执行项为空或任一事实变化时 SHALL 返回 `API_META_CONFLICT`。
- 对被删除记录释放的旧权限码，若已不再被任何菜单、API 或非受保护角色引用（允许仅剩受保护 `admin` 角色自动挂载），系统 SHALL 回收该权限记录及 `admin` 关联并递增受影响用户授权版本。

#### Scenario: 预览并批量清理无菜单绑定的 metadata_only 接口
- **WHEN** 管理员请求 `operation="prune-metadata-only"` 预览并提交未过期的 fingerprint
- **THEN** 预览列出全部无菜单绑定的可执行项与有菜单绑定的阻塞项（含关联菜单）
- **AND** 提交在单事务内硬删除全部无绑定 `metadata_only` 记录，保留有菜单绑定的记录不变
- **AND** 系统按孤立权限回收规则清理不再被引用的废弃权限并递增受影响用户授权版本

#### Scenario: 预览后并发新增菜单绑定导致批量清理冲突
- **WHEN** 预览时某条 `metadata_only` 接口无菜单绑定，在提交前被并发绑定到菜单
- **THEN** 提交 SHALL 返回 `API_META_CONFLICT` 并回滚全部删除与权限清理操作

#### Scenario: 无可清理项时禁止提交批量清理
- **WHEN** 当前不存在无菜单绑定的 `metadata_only` 接口（无漂移记录或全部被菜单绑定阻塞）
- **THEN** 预览标记无可执行项，提交 SHALL 返回 `API_META_CONFLICT` 且不产生任何数据库写入

### Requirement: API 动态权限校验
系统 SHALL 基于 API 元数据动态校验管理员接口访问权限。

#### Scenario: API 已启用且用户有权限
- **WHEN** 已认证用户请求 `/api/admin` 下的接口
- **AND** API 元数据中 `status = 1`
- **AND** 用户拥有该 API 绑定的 `permission_code`
- **THEN** 系统允许请求继续

#### Scenario: API 未配置
- **WHEN** 已认证用户请求 `/api/admin` 下的接口
- **AND** 系统找不到匹配 `method + c.FullPath()` 的 API 元数据
- **THEN** 系统拒绝请求

#### Scenario: API 已禁用
- **WHEN** 已认证用户请求的 API 元数据 `status != 1`
- **THEN** 系统拒绝请求

#### Scenario: 普通管理员角色缺少权限码
- **WHEN** 已认证用户不是超级管理员
- **AND** API 需要认证
- **AND** API 未绑定权限码或用户不拥有该权限码
- **THEN** 系统拒绝请求

#### Scenario: 超级管理员兜底
- **WHEN** 已认证用户持有启用的 `admin(global, 0)` 角色绑定
- **AND** 请求不是被禁用的 API
- **THEN** 系统允许请求继续

#### Scenario: 首次同步例外
- **WHEN** 持有启用 `admin(global, 0)` 绑定的超级管理员调用 `POST /api/admin/apis/sync` 或 `POST /api/admin/apis/sync-permissions`
- **THEN** 系统允许请求用于初始化 API 元数据

### Requirement: API 生成按钮菜单
系统 SHALL 支持从启用且需要认证的 API Metadata 生成按钮菜单，并保持菜单/API/权限事务一致。

- 父级菜单必须存在、未删除，且类型为目录或页面。
- 生成的菜单必须为启用的按钮类型、无 path/component，并与 API 建立 menu/API 关系。
- 公开、停用或不存在的 API SHALL 被拒绝。
- 生成操作 SHALL 遵循 fingerprint 约束；失败时回滚按钮、关系、权限和版本事实。

#### Scenario: 从 API 生成按钮
- **WHEN** 管理员为启用且需要认证的 API 提交目录或页面父级、按钮名称、排序及当前 fingerprint
- **THEN** 系统在同一事务中创建按钮菜单、绑定 API、确保权限记录并返回按钮事实
- **AND** 按现有规则处理受影响用户授权版本

#### Scenario: 父级不是目录或页面
- **WHEN** 管理员选择按钮作为生成按钮的父级
- **THEN** 系统返回 API Metadata 验证或冲突错误
- **AND** 不创建菜单、不写入 menu/API、不修改权限或版本

#### Scenario: 公开或停用 API 生成按钮
- **WHEN** API 的 `need_auth=0` 或 `status!=1`
- **THEN** 系统拒绝生成按钮
- **AND** 不留下孤立按钮或部分权限事实

#### Scenario: 从 API 生成按钮菜单
- **WHEN** 管理员调用 `POST /api/admin/apis/:id/menu-button`
- **AND** 提交父级菜单 ID、按钮名称和排序
- **THEN** 系统校验 API 存在、已启用且需要认证
- **AND** 系统校验父级菜单存在
- **AND** 系统在同一数据库事务中创建 `type = 3` 的按钮菜单
- **AND** 系统将按钮菜单权限码设置为 API 权限码
- **AND** 系统写入 `menu_apis` 关联
- **AND** 系统确保权限表存在对应权限码

#### Scenario: API 缺少权限码时生成按钮
- **WHEN** 管理员从没有权限码的 API 生成按钮菜单
- **THEN** 系统根据 `method + path` 自动生成 API 权限码
- **AND** 系统在同一数据库事务中同步写入 API、菜单、`menu_apis` 和权限表

#### Scenario: 生成按钮事务失败
- **WHEN** API 权限码、按钮菜单、`menu_apis` 或权限记录任一步写入失败
- **THEN** 系统 SHALL 回滚本次生成按钮操作的全部数据库写入
- **AND** 系统 SHALL NOT 留下孤立按钮、部分关联或未完成的权限码

#### Scenario: 公开 API 不能生成按钮权限
- **WHEN** 管理员尝试从 `need_auth = 0` 的 API 生成按钮菜单
- **THEN** 系统拒绝请求

### Requirement: 消息与邮箱接口元数据
系统 SHALL 将消息、WebSocket ticket/upgrade、死信管理和邮箱验证接口纳入 Route Catalog Snapshot、API Metadata 和统一错误契约。

#### Scenario: WebSocket 原生协议文档
- **WHEN** Route Catalog 声明采用 `Public` 访问等级并通过一次性 ticket 鉴权的 WebSocket upgrade 入口
- **THEN** OpenAPI operation SHALL 标记 `x-native-protocol: websocket`
- **AND** 请求 SHALL 声明无 body，101 Switching Protocols SHALL 声明无 JSON body，升级前错误 SHALL 使用统一四字段错误信封

#### Scenario: 受保护消息和邮箱入口同步
- **WHEN** App 同步 Route Catalog
- **THEN** 消息、死信和邮箱验证入口 SHALL 具有稳定默认 Permission Code、认证等级和审计分类
- **AND** API Metadata 或权限同步 SHALL NOT 从 Gin Engine 动态发现路由

#### Scenario: 死信 Outbox 重放权限
- **WHEN** 请求 `GET /api/admin/message-outboxes` 或 `POST /api/admin/message-outboxes/:id/replay`
- **THEN** 接口 SHALL 要求对应权限码并在业务层要求全量作用域（`scope.All`）
- **AND** 重放接口 SHALL 声明默认 Permission Code `admin.messages.outbox.replay`
- **AND** 重放接口 SHALL 仅接受 `dead` 状态的 Outbox

#### Scenario: Consumer 死信管理权限
- **WHEN** 请求 Consumer DLQ 查询、重放或丢弃入口
- **THEN** 接口 SHALL 要求对应权限码并在业务层要求全量作用域（`scope.All`）
- **AND** 接口 SHALL 声明默认 Permission Code `admin.messages.dead-letter.manage`

#### Scenario: 消息接口动态授权
- **WHEN** 非超级管理员请求消息、公告、消息分类或死信管理入口
- **AND** API Metadata 已启用且用户拥有对应消息 Permission Code
- **THEN** 系统 SHALL 允许请求进入 Messaging Handler
- **AND** 用户缺少权限或超出该权限码由角色绑定求得的组织数据范围时 SHALL 拒绝请求

#### Scenario: WebSocket 成功帧不创建 API 权限
- **WHEN** 权限同步处理消息 WebSocket 路由
- **THEN** WebSocket 成功帧和 RabbitMQ Exchange/Queue SHALL NOT 被错误创建为 API Permission Code

#### Scenario: 邮箱验证接口契约
- **WHEN** Identity 提供邮箱验证注册、确认、重发接口
- **THEN** Route Catalog SHALL 将接口标记为 Authenticated（注册除外）并纳入 API Metadata
- **AND** 确认接口 SHALL 使用四字段 JSON 错误响应且不得通过 GET 改变状态
- **AND** 用户资料响应 SHALL 只包含 `email`、`pending_email` 和 `email_verified`

#### Scenario: 邮箱更新错误契约
- **WHEN** 用户资料更新提交非空 `email`
- **THEN** OpenAPI Request Schema SHALL 要求 `current_password`
- **AND** 缺失或不匹配时 SHALL 声明 HTTP 422 与 `IDENTITY_CURRENT_PASSWORD_INVALID`
- **WHEN** SMTP 投递不可用、候选邮箱冲突或验证邮件请求被节流
- **THEN** Route Descriptor SHALL 声明稳定 HTTP 503、409 或 429 Identity 错误及 429 的 `Retry-After`
- **AND** 错误 data SHALL NOT 暴露邮箱、token、SMTP 信息或已提交状态

### Requirement: 接口管理页面
正式工作台 SHALL 提供基于真实 API Metadata 的分页接口管理页面，并 SHALL 将 Route Catalog 作为路由与期望访问策略的事实来源。

- 页面 SHALL 支持关键词、分组、HTTP Method、status、NeedAuth、NeedAudit、RouteState 和分页筛选；`route_state` SHALL 由当前 Route Catalog Snapshot 投影后在服务端过滤。
- Method、Path、NeedAuth、API ID、RouteState 以及 Catalog 期望值（`expected_need_auth`、`expected_permission_code`）SHALL 只读。
- 页面 SHALL 不提供手工创建 API；新增 Metadata 通过 Route Catalog 同步产生。
- 页面可编辑名称、分组、permission_code、备注、排序、status 和 need_audit。
- 当接口处于 `access_mismatch` 状态时，详情面板 SHALL 并排展示当前值与 Route Catalog 期望值（`expected_need_auth` 与 `expected_permission_code`），并提供明确的「按 Catalog 对齐」预览确认操作。

#### Scenario: 分页查询接口
- **WHEN** 具有 API 查询权限的管理员打开 `/apis`、设置筛选条件或翻页
- **THEN** 页面请求真实分页接口并显示服务端总数、页码和结果
- **AND** 筛选条件可以从 URL query 恢复
- **AND** 当请求包含 `route_state` 筛选时，返回结果和总数 SHALL 只包含该状态的 API Metadata

#### Scenario: 服务端筛选 RouteState
- **WHEN** 管理员按 `matched`、`metadata_only`、`catalog_only` 或 `access_mismatch` 筛选接口列表
- **THEN** 现有 API 列表接口按当前 Route Catalog Snapshot 服务端过滤
- **AND** 分页总数与结果只反映筛选后的记录

#### Scenario: 查看 RouteState 与授权漂移对比
- **WHEN** API Metadata 返回 `matched`、`metadata_only`、`catalog_only` 或 `access_mismatch`
- **THEN** 页面显示对应文字标签和诊断说明
- **AND** 当状态为 `access_mismatch` 时，详情页展示当前 `NeedAuth` / `permission_code` 与 Route Catalog 期望值对比，并提供「按 Catalog 对齐」入口
- **AND** 页面不把 Metadata 当作动态路由来源

#### Scenario: 编辑允许字段
- **WHEN** 管理员编辑名称、分组、权限码、备注、排序、status 或 need_audit
- **THEN** 页面先请求影响预览并展示授权影响
- **AND** 确认后提交 fingerprint
- **AND** 不提供 Method、Path 或 NeedAuth 的编辑控件

### Requirement: 接口管理页面的同步和按钮生成
接口管理页面 SHALL 提供 Route Catalog 同步、权限同步、按 Catalog 对齐（单条与批量）、废弃 `metadata_only` 批量清理、单条 API 删除和生成按钮菜单的真实预览提交流程。

#### Scenario: 同步 Route Catalog
- **WHEN** 管理员发起 API 路由同步
- **THEN** 页面展示待新增、跳过、metadata_only、catalog_only、access_mismatch 和冲突摘要
- **AND** 预览不修改 Metadata、权限或授权版本
- **AND** 只有无冲突且用户确认后才能提交 fingerprint

#### Scenario: 单条与批量按 Catalog 对齐
- **WHEN** 管理员在 `access_mismatch` 详情页点击「按 Catalog 对齐」或在同步面板点击「预览批量对齐」
- **THEN** 页面调用 `operation="align"` 预览并展示本次待对齐接口明细与任何被菜单绑定阻塞的接口及关联菜单
- **AND** 单条阻塞或批量无可执行项时禁用确认提交按钮并说明阻塞原因
- **AND** 存在可执行项且管理员确认后提交 fingerprint 调用 `POST /api/admin/apis/align`，完成后刷新列表与详情

#### Scenario: 批量清理仅 Metadata 接口
- **WHEN** 管理员在同步面板点击「预览清理仅 Metadata」
- **THEN** 页面调用 `operation="prune-metadata-only"` 预览并展示待删除接口列表与被菜单绑定阻塞的接口及关联菜单
- **AND** 无可执行项时禁用确认按钮并说明原因
- **AND** 存在可执行项且确认后提交 fingerprint 调用 `POST /api/admin/apis/prune-metadata-only`，完成后刷新列表并展示删除与回收统计

#### Scenario: 从 API 生成按钮菜单
- **WHEN** 管理员为启用且需要认证的 API 选择目录或页面父级、输入按钮名称和排序
- **THEN** 页面展示按钮、API 关系、权限码和用户影响预览
- **AND** 确认后提交 fingerprint 创建按钮
- **AND** 按钮父级非法时不创建任何菜单、关系或权限事实

#### Scenario: 删除单条接口 Metadata
- **WHEN** 管理员在详情页请求删除单条 API 并确认当前影响预览
- **THEN** 页面提交 fingerprint 并在成功后移除列表记录
- **AND** fingerprint 过期时显示冲突且不显示成功
