# rbac Specification

## Purpose

RBAC 模块负责角色模板（含 `scope_level`）、权限、权限分组、作用域角色绑定（`user_role_bindings`）、角色权限关系、按操作权限码求解的数据范围，以及供前后端授权使用的权限码生成。

## Requirements

### Requirement: 角色 CRUD
系统 SHALL 允许管理员创建、查询、修改和删除角色模板。每个角色模板 SHALL 持有 `scope_level`（`global` 或 `scoped`，创建时省略默认 `scoped`），用于约束该模板允许绑定的作用域层级，而不再承载具体组织清单或角色级静态数据范围。

普通角色修改 `scope_level` 时，`global -> scoped` SHALL 始终允许；`scoped -> global` SHALL 仅在该角色在 `user_role_bindings` 中不存在任何非 `global` 绑定时允许，存在非 `global` 绑定时返回 `409 AUTHZ_CONFLICT`。更新请求省略或传入 `null` 保持原 `scope_level`，显式空字符串或非法值返回 `422 AUTHZ_VALIDATION_INVALID`。

普通角色硬删除 SHALL 在同一事务清理 `user_role_bindings`、`role_permissions` 和 Navigation 持有的 `role_menus`，并处理全部实际原绑定用户版本；共享 Menu 与 Permission 资源不得随角色删除。删除与新增引用 SHALL 共享角色生命周期提交保障。

角色description更新 SHALL 区分遗漏与显式空字符串：遗漏保持，显式空清空，非空替换。name/code的显式空值不是合法清空，系统 SHALL 拒绝整次请求；清空不绕过现有角色保护、唯一性及事务约束。

配置写入 SHALL 先满足身份、权限、保护、引用、适用范围及既有并发前提，再比较完整规范化目标事实；合法同值或等价配置成功且不提升版本。真实字段或派生关系变化仍按现行依赖规则失效；不能用RowsAffected、更新时间或最终有效权限相同代替业务事实比较。

#### Scenario: 创建角色
- **WHEN** 管理员提交唯一的角色名称、角色编码及可选 `scope_level`（省略时默认 `scoped`）
- **THEN** 系统创建包含名称、编码、描述、排序、状态和 `scope_level` 的角色模板

#### Scenario: 查询角色列表
- **WHEN** 管理员查询角色列表
- **THEN** 系统按排序和 ID 返回分页角色列表，每项包含 `scope_level`

#### Scenario: 修改角色
- **WHEN** 管理员修改角色，并且新名称、新编码和 `scope_level` 转换均合法
- **THEN** 系统应用提交的字段
- **AND** 仅本次角色配置事实真实变化时，系统使该角色已绑定用户的旧 token 失效

#### Scenario: 角色模板层级收缩冲突
- **WHEN** 管理员尝试将 `scoped` 角色修改为 `global`，且 `user_role_bindings` 中仍存在指向该角色的 `self`、`org` 或 `org_tree` 绑定
- **THEN** 系统 SHALL 返回 `409 AUTHZ_CONFLICT` 并拒绝整次更新，不修改角色或任何绑定

#### Scenario: 超级管理员角色受保护
- **WHEN** 管理员尝试修改或删除编码为 `admin` 的角色
- **THEN** 系统拒绝操作

#### Scenario: 删除角色
- **WHEN** 管理员删除非保护角色
- **THEN** 系统删除该角色在 `user_role_bindings` 中的全部绑定记录
- **AND** 系统硬删除角色记录
- **AND** 系统使原持有该角色绑定的用户旧 token 失效

#### Scenario: 普通角色跨模块清理
- **WHEN** 合法普通角色删除存在角色绑定、权限与菜单映射
- **THEN** 系统 SHALL 原子清理 `user_role_bindings`、`role_permissions` 与 `role_menus` 三类映射、删除角色并处理实际原绑定用户版本
- **AND** 不得删除共享菜单或权限；任一步失败回滚本请求全部事实与版本

#### Scenario: 绑定先提交后合法删除
- **WHEN** 角色绑定先成功提交，后续删除仍满足保护/范围等前提
- **THEN** 系统 SHALL 允许两次成功，删除包括新关联在内的适用关系并处理其真实用户版本
- **AND** 不得因删除早期预读漏掉新成员的版本影响

#### Scenario: 删除先提交后新增绑定
- **WHEN** 角色删除已经成功，另一个关联请求随后进入提交判断
- **THEN** 系统 SHALL 拒绝新增已删除角色引用，不重建角色或留下关系/版本部分写入

#### Scenario: 角色说明显式清空
- **WHEN** 合法普通角色请求明确提交description为空字符串
- **THEN** 系统 SHALL 清空角色说明，未提交的其他字段保持原值

#### Scenario: 角色说明遗漏保持
- **WHEN** 合法更新其他字段但省略description
- **THEN** 系统 SHALL 保持原说明，不因DTO零值意外清空

#### Scenario: 拒绝清空角色必填标识
- **WHEN** 更新明确提交空name或code，即使同时有合法description
- **THEN** 系统 SHALL 拒绝整次请求，不部分清空说明或改变版本

#### Scenario: 角色同值与真实展示变化分开
- **WHEN** 普通角色合法更新字段全部同值，或名称/说明/排序等展示配置真正变化
- **THEN** 系统 SHALL 对真正同值不提升版本，对真实展示配置变化仍使角色依赖用户失效
- **AND** 完全无可更新字段仍拒绝；另一角色重复授权不豁免真实配置变化

### Requirement: 管理员按 ID 查询角色详情
系统 SHALL 提供受 `admin.roles.id.get` 权限码保护的 `GET /api/admin/roles/:id`，返回指定角色的稳定 ID、名称、编码、描述、排序、状态和 `scope_level`，供角色独立详情页使用；该读取 SHALL NOT 修改角色授权或用户会话。

#### Scenario: 读取存在的角色
- **WHEN** 具有 `admin.roles.id.get` 权限的管理员按 ID 查询一个已存在的角色
- **THEN** 系统返回该角色的身份、状态及 `scope_level` 详情，包括编码为 `admin` 的受保护角色

#### Scenario: 角色不存在
- **WHEN** 管理员按 ID 查询不存在的角色
- **THEN** 系统返回未找到错误，而不是用列表中的其他角色代替

#### Scenario: 缺少角色详情权限
- **WHEN** 已认证用户缺少 `admin.roles.id.get` 权限而请求角色详情
- **THEN** 系统拒绝读取该管理接口

### Requirement: 角色绑定只读查询与用户定向绑定
系统 SHALL 通过 `GET /api/admin/roles/:id/bindings`（权限码 `admin.roles.id.bindings.get`）提供按操作者数据范围过滤的只读角色绑定视图，不再提供以角色为中心的整组用户覆盖写接口；用户角色绑定写入 SHALL 统一经 `PUT /api/admin/users/:id/role-bindings`（权限码 `admin.users.id.role-bindings.put`）逐人执行。

逐人角色绑定写入 SHALL 保持独立版本行锁与 Ensure 初始规则，先校验 `expected_access_version` 及身份、范围、Scope Ceiling、Grant Ceiling 与引用前提，再比较可管辖绑定集合是否真实变化；合法无变化返回当前版本且不调用 `EnsureAndIncrement`，真实变化仅提升目标用户一次并原样保留操作者不可管辖的既有绑定。真实修改先提交后携旧版本的 no-op 仍返回 `409 AUTHZ_CONFLICT`；失败时本请求 Ensure 创建的版本行随事务回滚。

停用普通用户与停用普通角色本身不是拒绝预配置绑定的理由；但运行时权限与作用域求解仅采纳启用角色的绑定，且直接修改受保护用户或 `admin` 角色绑定 SHALL 一律拒绝。

#### Scenario: 查询角色当前绑定
- **WHEN** 具有 `admin.roles.id.bindings.get` 权限的管理员查询指定角色的绑定视图
- **THEN** 系统按操作者在该权限码下求得的用户与组织范围过滤并返回 `{ role_id, binding_count, user_count, has_unmanaged_bindings, bindings }`
- **AND** `bindings` 每项包含 `user_id`、`username`、`nickname`、`user_status`、`scope_type`、`organization_id` 与 `organization_name`，无可见绑定时返回空数组 `[]`
- **AND** 存在不在操作者可见范围内的绑定或已软删除用户的绑定时，`has_unmanaged_bindings` SHALL 为 `true` 且不泄露范围外或已删除用户与组织详情

#### Scenario: 停用普通用户或停用普通角色可预配置绑定
- **WHEN** 目标普通用户或目标普通角色存在但处于停用状态，且请求满足范围、保护、Scope Ceiling、Grant Ceiling 和引用前提
- **THEN** 系统 SHALL 允许正常写入角色绑定，不因此授予当前登录或运行时有效授权

#### Scenario: 直接操作 admin 角色绑定被拒绝
- **WHEN** 管理员尝试在用户绑定请求中新增、保留修改或触及 `admin` 角色绑定，或目标用户持有受保护身份
- **THEN** 系统 SHALL 返回 `409 AUTHZ_CONFLICT` 拒绝整次请求，不修改绑定或提升版本

#### Scenario: 逐人角色绑定等价提交不提升版本
- **WHEN** 规范化去重后的目标可管辖绑定集合与当前可管辖绑定集合完全等价，且 `expected_access_version` 及全部校验前提均通过
- **THEN** 系统 SHALL 返回当前 `access_version` 且不提升版本，也不重建保留行或扰动范围外绑定

### Requirement: 作用域角色绑定与按权限码求解
系统 SHALL 使用四元组 `user_role_bindings(user_id, role_id, scope_type, organization_id)` 持久化用户与角色模板的静态作用域绑定，并按每次业务操作对应的精确权限码求解有效组织与用户数据范围。

`scope_type` SHALL 仅取 `global`、`self`、`org` 或 `org_tree`：
- `global` 与 `self` 绑定 SHALL 满足 `organization_id = 0`；
- `org` 与 `org_tree` 绑定 SHALL 满足 `organization_id > 0` 且指向现存组织单位；
- `scope_level = global` 的角色模板 SHALL 仅允许 `scope_type = global`（且 `organization_id = 0`）；
- `scope_level = scoped` 的角色模板 SHALL 允许全部 4 种 `scope_type`。

数据范围求解（`ResolveOrgScope`、`ResolveOrgManageScope`、`ResolveUserScope`、`ResolveUserManageScope`）SHALL 显式接收操作权限码 `permCode`（空字符串直接返回 `422 AUTHZ_VALIDATION_INVALID`）：
1. 若操作者持有启用的 `admin` 角色且绑定为 `(global, 0)`，系统 SHALL 直接短路返回全量作用域（`All = true`）；
2. 否则系统 SHALL 仅筛选所绑启用角色确实持有该 `permCode` 的绑定集合：
   - 匹配集合为空时返回空作用域（`All = false` 且 ID 集合为空），不得隐式附带操作者本人，避免无交集权限之间的跨组织权限串联；
   - 匹配集合含 `global` 时返回全量作用域；
   - `org` 绑定仅加入目标单组织 ID，`org_tree` 绑定由 Authorization 一次性批量展开组织后代并合并（下游调用方不得再对组织作用域做二次后代展开）；
   - 用户作用域汇总匹配组织集合下的当前组织成员，并在存在任意匹配绑定（含 `self`）时并入操作者自身 ID；
3. `user_organizations` 仅用于人事归属展示、确定组织内包含哪些成员以及消息动态受众，SHALL NOT 再用于计算操作者自身的管理作用域。

只要 `user_role_bindings` 中仍存在指向目标组织的 `org` 或 `org_tree` 绑定（无论角色是否启用），删除该组织 SHALL 被拒绝；删除已不存在的组织后，新建指向该组织的绑定 SHALL 被拒绝。

#### Scenario: 按权限码隔离跨组织角色绑定
- **WHEN** 同一用户持有组织 A 的管理角色绑定（含写权限）与组织 B 的只读角色绑定（仅含读权限）
- **THEN** 该用户执行读操作时作用域覆盖组织 A 与组织 B
- **AND** 该用户执行写操作时作用域仅覆盖组织 A，不因只读绑定扩散到组织 B

#### Scenario: 无匹配权限绑定时返回空作用域
- **WHEN** 非超级管理员在求解某项操作权限码时没有任何持有该权限码的启用角色绑定
- **THEN** 系统 SHALL 返回空组织作用域与空用户作用域，不隐式包含操作者本人

#### Scenario: 角色模板层级约束绑定类型
- **WHEN** 请求为 `scope_level = global` 的角色提交 `self`、`org` 或 `org_tree` 绑定，或为 `global`/`self` 传入非零 `organization_id`，或为 `org`/`org_tree` 传入 `0` 或不存在组织
- **THEN** 系统 SHALL 返回 `422 AUTHZ_VALIDATION_INVALID` 并拒绝整次请求

#### Scenario: 单组织与子树绑定语义隔离
- **WHEN** 用户仅对父组织持有 `org` 绑定（不含 `org_tree`）
- **THEN** 系统求解出的组织作用域 SHALL 仅包含该父组织本身，不得自动包含其子组织

#### Scenario: 组织存在角色绑定引用阻止删除
- **WHEN** 仍有 `org` 或 `org_tree` 角色绑定引用目标组织（不论角色启用状态）
- **THEN** 组织删除请求 SHALL 返回 `409 ORG_CONFLICT` 并拒绝整次删除，不自动清理绑定或变更作用域

#### Scenario: 已删除组织拒绝新建绑定
- **WHEN** 组织已合法删除后请求新建指向该组织的 `org` 或 `org_tree` 角色绑定
- **THEN** 系统 SHALL 拒绝整次绑定写入，不留下孤立绑定或提升版本

#### Scenario: 全局无死锁事务加锁顺序
- **WHEN** 角色修改、角色删除、用户角色绑定写入与组织删除/移动并发执行
- **THEN** 写事务 SHALL 遵循统一的加锁顺序（`organizations` → `user_access_versions` → `users` → 升序 `roles` → `user_role_bindings FOR UPDATE`），避免锁反转死锁并在并发漂移时受控返回冲突

### Requirement: 超级管理员兜底初始化
系统 SHALL 在启动时保证新 RBAC 体系中存在启用的超级管理员。

初始化中的管理员存在性和角色绑定读取 SHALL 区分业务不存在与查询失败；读取失败 SHALL 返回错误，不得当成无管理员或无绑定继续恢复、创建或误提升用户。失败的初始化阶段 SHALL 回滚并阻止本次应用提供HTTP服务；此前成功阶段不因此撤销，Seed授权版本规则保持不变。

#### Scenario: admin 角色不存在
- **WHEN** 服务启动并完成数据库迁移
- **AND** `roles.code = admin` 不存在
- **THEN** 系统自动创建启用状态且 `scope_level = global` 的 `admin` 角色模板

#### Scenario: 已存在启用超级管理员
- **WHEN** 服务启动时已经存在启用且未软删除的用户在 `user_role_bindings` 中持有启用 `roles.code = admin` 的 `(scope_type = global, organization_id = 0)` 绑定
- **THEN** 系统不创建新的超级管理员
- **AND** 系统不重置现有超级管理员密码

#### Scenario: 没有启用超级管理员
- **WHEN** 服务启动时不存在上述启用超级管理员全局绑定
- **THEN** 系统使用配置中的管理员用户名、邮箱、昵称和环境变量中的密码创建超级管理员用户
- **AND** 系统在 `user_role_bindings` 中为该用户写入 `(admin_role_id, scope_type = global, organization_id = 0)` 绑定

#### Scenario: 配置用户名已存在但未绑定 admin 角色
- **WHEN** 配置中的管理员用户名已经存在
- **AND** 该用户未在 `user_role_bindings` 中持有 `roles.code = admin` 的绑定
- **THEN** 系统拒绝启动，避免误提升普通用户权限

#### Scenario: 管理员身份判断
- **WHEN** 系统判断用户是否为全局超级管理员
- **THEN** 系统只依据 `users -> user_role_bindings(scope_type = global, organization_id = 0) -> roles.code = admin`（且角色启用）
- **AND** 系统不依据 `users.role = admin`

#### Scenario: 启用管理员存在性读取失败
- **WHEN** 已有启用用户绑定启用admin角色，仅用于判断该事实的查询报错，后续存储仍可用
- **THEN** 系统 SHALL 返回启动初始化错误，不重写既有密码、不新增管理员或改变本阶段用户身份/绑定
- **AND** 本次应用不进入HTTP服务，Seed不创建或修复user_access_versions

#### Scenario: 配置用户名角色绑定读取失败
- **WHEN** 不存在已识别启用管理员，配置用户名存在，但其绑定读取报错
- **THEN** 系统 SHALL 传播读取错误，不将其伪装成普通用户名冲突或已确认无绑定
- **AND** 不得恢复密码、提升身份或提交本阶段部分写入

#### Scenario: 错误消除后重新启动
- **WHEN** 相同配置在存储恢复后重跑初始化
- **THEN** 系统 SHALL 按真实管理员事实执行既有幂等兜底规则
- **AND** 保留已成功阶段，不重复创建关系或重置已启用管理员密码

### Requirement: 权限 CRUD
系统 SHALL 允许管理员创建、查询、修改和删除权限记录。

权限ID关联写入与权限删除 SHALL 保持提交时引用合法；成功删除后不得再成功新增指向该已删除Permission实体的role_permissions。普通权限删除可按现行生命周期清理admin引用，但不得改写admin用户身份与全局模板层级。

权限group标签更新 SHALL 区分遗漏、显式空字符串和非空值；遗漏保持，显式空清空。此处group是权限标签而非PermissionGroup资源ID，系统 SHALL 保持现有不可修改权限码及其他校验规则。

#### Scenario: 创建权限
- **WHEN** 管理员提交唯一的权限码
- **THEN** 系统创建包含名称、权限码、分组和排序的权限

#### Scenario: 查询权限列表
- **WHEN** 管理员查询权限列表
- **THEN** 系统按排序和 ID 返回分页权限列表

#### Scenario: 修改权限
- **WHEN** 管理员修改权限名称、分组或排序
- **THEN** 系统应用提交的字段
- **AND** 系统不修改权限码

#### Scenario: 删除权限
- **WHEN** 管理员删除权限
- **THEN** 系统删除该权限对应的角色权限关联
- **AND** 系统硬删除权限记录
- **AND** 系统使受影响角色下用户的旧 token 失效

#### Scenario: 权限删除与新角色引用交错
- **WHEN** 权限删除先提交或权限绑定先合法提交再删除
- **THEN** 系统 SHALL 分别拒绝删除后的新引用，或按合法先后清理已提交引用并原子处理实际影响用户
- **AND** 不因事务时间重叠就要求两次请求必有一方失败

#### Scenario: 清空权限分组标签
- **WHEN** 合法权限更新显式提交group为空字符串
- **THEN** 系统 SHALL 清空该权限标签，未提交字段保持不变，不删除分组或权限资源

#### Scenario: 拒绝清空权限必填名称
- **WHEN** 请求明确提交空权限名称
- **THEN** 系统 SHALL 拒绝整次更新，不部分应用其他字段

### Requirement: 角色权限分配
系统 SHALL 允许管理员替换某个角色拥有的权限列表。

管理端直接编辑admin角色权限 SHALL 拒绝。普通角色的原始权限ID SHALL 全部合法且存在，再去重；Permission没有启停字段，系统 SHALL NOT 为统一校验新增权限状态前提。

配置写入 SHALL 先满足身份、权限、保护、引用、适用范围及既有并发前提，再比较完整规范化目标事实；合法同值或等价配置成功且不提升版本。真实字段或派生关系变化仍按现行依赖规则失效；不能用RowsAffected、更新时间或最终有效权限相同代替业务事实比较。

#### Scenario: 分配权限到角色
- **WHEN** 管理员提交角色 ID 和权限 ID 列表
- **THEN** 系统以本次合法提交的去重权限集完整替换该角色已有的角色权限配置
- **AND** 合法等价集合不重建关系；真实配置变化沿既有关系写入规则处理
- **AND** 仅权限关系真实变化时，系统使该角色下用户的旧 token 失效

#### Scenario: 查询角色权限
- **WHEN** 管理员查询某个角色拥有的权限
- **THEN** 系统返回该角色的权限列表，并按排序排列
- **AND** 如果没有权限，系统返回空列表

#### Scenario: 非法权限ID整次拒绝
- **WHEN** 普通角色权限替换包含0或不存在权限
- **THEN** 系统 SHALL 拒绝全部写入，旧权限关联与版本保持不变

#### Scenario: admin权限关联受保护
- **WHEN** 管理端尝试直接替换admin角色权限
- **THEN** 系统 SHALL 拒绝；合法初始化及普通对象生命周期的受控引用清理按其明确契约处理

#### Scenario: 等价角色权限集合
- **WHEN** 全部原始权限合法且去重后与当前权限集合相同，其他写入前提均满足
- **THEN** 系统 SHALL 成功且不提升版本，不重建等价关系

#### Scenario: 等价请求仍不得绕过保护
- **WHEN** 被保护角色或非法引用伪装为同集合请求
- **THEN** 系统 SHALL 先按保护或引用规则拒绝，不以no-op放行

### Requirement: 用户有效权限码
系统 SHALL 从用户启用的角色绑定中去重推导该用户的有效权限码并集（供路由访问控制与导航上下文使用）。

#### Scenario: 用户拥有角色权限
- **WHEN** 系统为用户生成访问快照或授权上下文
- **THEN** 系统通过用户启用的 `user_role_bindings`（按角色去重）和 `role_permissions` 收集权限码并集

#### Scenario: 用户没有权限
- **WHEN** 用户没有任何可用的角色权限关联
- **THEN** 系统不返回权限码

### Requirement: 权限码列表
系统 SHALL 提供所有权限码，用于前端按钮级权限控制。

#### Scenario: 请求权限码列表
- **WHEN** 管理员调用权限码列表接口
- **THEN** 系统按分组和排序返回全部权限码
- **AND** 如果没有权限码，系统返回空列表而不是 null

### Requirement: 路由权限同步
系统 SHALL 能够从 Route Catalog 的已校验路由快照同步缺失的权限记录，而不是扫描已注册的 Gin 路由。

#### Scenario: 同步创建缺失权限
- **WHEN** 管理员调用 `POST /api/admin/permissions/sync`
- **THEN** 系统读取 Route Catalog Snapshot
- **AND** 系统跳过 `Public` 路由
- **AND** 系统根据受保护 Route Descriptor 的默认 Permission Code 创建缺失权限码；没有默认值时按既有 `method + path` 规则生成
- **AND** 系统只为不存在的权限码创建记录
- **AND** 系统 SHALL NOT 通过扫描 Gin Engine 发现路由

#### Scenario: 启动 Seed 同步权限
- **WHEN** App 启动执行权限 Seed
- **THEN** Seed SHALL 消费与 API Metadata 和 API Doc 相同的 Route Catalog Snapshot
- **AND** Seed SHALL 保持幂等，不重复创建已有权限码
- **AND** Route Catalog 收集和 Gin 路由注册 SHALL NOT 隐式创建权限记录

### Requirement: 权限分组 CRUD
系统 SHALL 允许管理员维护权限分组。

#### Scenario: 创建权限分组
- **WHEN** 管理员提交唯一的分组名称
- **THEN** 系统创建包含名称和排序的权限分组

#### Scenario: 修改权限分组
- **WHEN** 管理员修改分组名称或排序
- **THEN** 系统应用提交的字段

#### Scenario: 删除权限分组
- **WHEN** 管理员删除权限分组
- **THEN** 系统硬删除该分组记录

### Requirement: 管理端受保护身份与角色关联
管理端保护身份 SHALL 依据用户与现存roles.code=admin的实际关联，不受该角色启停状态影响，也不等同于当前有效管理员授权。直接修改受保护身份或admin关联 SHALL 拒绝；合法普通共享配置对操作者的间接影响不得被误判为直接本人写入。

#### Scenario: 停用admin角色不解除身份保护
- **WHEN** 目标用户仍关联现存admin角色但该角色已停用
- **THEN** Identity、Authorization与Organization管理写入 SHALL 继续应用受保护身份规则
- **AND** 运行时有效权限仍按启停规则判断，不因保护身份授予权限

#### Scenario: 允许非保护共享配置间接影响操作者
- **WHEN** 有权限者修改普通共享角色的权限或菜单，且本人属于该配置依赖用户
- **THEN** 系统 SHALL 允许满足其他前提的操作，操作者版本按正常依赖规则处理
- **AND** 不得豁免本人失效，也不得仅因间接影响本人拒绝整个配置写入


### Requirement: 组织层级范围根依赖失效
组织结构变化的受影响用户 SHALL 按实际 `org_tree` 角色绑定事实依赖确定：仅当持有启用非 `admin` 角色且 `scope_type = org_tree` 的绑定命中本次移动导致后代集合发生变化的祖先根（`changedHierarchyRootIDs`）时，该用户属于本次依赖集合，不再读取 `user_organizations`。`global`、`self` 与单组织 `org` 绑定不因父级移动触发层级失效；另一绑定提供的重复或 `global` 授权不得消除已有 `org_tree` 事实依赖，系统也不计算逐用户最终合并有效权限差分。

#### Scenario: 另一绑定授权不豁免子树层级依赖
- **WHEN** 用户的一条启用非 `admin` 的 `org_tree` 绑定命中此次改变后代集合的祖先根，即使另一条绑定提供重复或 `global` 授权
- **THEN** 系统 SHALL 仍按该 `org_tree` 事实依赖处理其版本

#### Scenario: 成员变化或非子树绑定不触发层级失效
- **WHEN** 只有组织成员关系（`user_organizations`）发生变化，或用户仅持有 `org`/`self`/`global` 绑定
- **THEN** 系统 SHALL 沿纯成员差量规则处理实际归属变化用户，不因组织移动额外失效非 `org_tree` 绑定用户或纯人事成员
