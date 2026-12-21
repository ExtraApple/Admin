# 角色管理

> 本文只保留角色模块边界和不可忽略的约束。接口路径、字段和响应 Schema 以本地 `http://localhost:8080/docs` 与 `http://localhost:8080/docs/openapi.json` 为准；当前行为以 [`openspec/specs/rbac/spec.md`](../../openspec/specs/rbac/spec.md) 为准。

## 模块边界

角色模板（含 `scope_level`）、作用域角色绑定（`user_role_bindings`）、角色权限和按权限码求解的数据范围由 `internal/authorization` 拥有。角色菜单用例和菜单树由 `internal/navigation` 拥有，即使接口路径包含 `/roles/:id/menus`。架构决策见 [ADR 0017](../adr/0017-scoped-rbac-role-bindings.md)。

## 关键规则

- 角色名称和编码必须唯一。
- 角色定位为纯权限与菜单模板，通过 `scope_level`（`global` / `scoped`，创建省略默认 `scoped`）约束可绑定作用域层级，不再持有静态组织范围清单；具体作用域在用户绑定时指定（`global` / `self` / `org` / `org_tree`）。
- 修改角色 `scope_level` 时，`global -> scoped` 始终允许；`scoped -> global` 仅在 `user_role_bindings` 中不存在指向该角色的非 `global` 绑定时允许，存在非 `global` 绑定返回 `409 AUTHZ_CONFLICT`。
- 编码为 `admin` 的超级管理员角色（`scope_level = global`）不可修改、删除或直接编辑权限/菜单；全局超级管理员身份以启用的 `admin(global, 0)` 绑定为准，停用 `admin` 角色仍保留受保护身份但不授予运行时权限。
- 角色 PUT 的 `description` 遗漏保持、显式空字符串清空、非空替换；`name`／`code`／`scope_level` 的显式空或纯空白整次拒绝。DTO 与 Application 均保留存在性，JSON `null` 表示未提交。真实字段或说明变化与绑定用户版本提升在同一事务完成。
- 角色权限和角色菜单分配为全量替换；角色与用户的绑定关系仅通过用户定向接口 `PUT /api/admin/users/:id/role-bindings` 维护（附 Scope Ceiling + Grant Ceiling、CAS 版本校验与范围外绑定保留），角色侧仅提供按操作者作用域裁剪的只读视图 `GET /api/admin/roles/:id/bindings`。
- 管理员的角色权限／菜单配置读取不等同于运行时授权；角色菜单返回所有显式已分配项，包括停用菜单。运行时仍按角色、用户、菜单的适用启停规则处理。
- 角色共享字段（含 `scope_level`、展示字段）、权限或菜单的真实配置变化会使当前绑定用户的旧 Access／Refresh 失效；合法同值或等价配置在保护、引用及并发前提满足后成功且不提升版本，不因另一角色提供重复授权而豁免真实变化。
- 停用普通用户／角色仍可合法预配置；权限／菜单配置不新增一套组织数据范围。合法普通共享配置可以间接影响操作者，仍按当前规则失效其旧会话，不能套用直接本人写入禁令。
- 普通角色删除按统一锁序锁定角色与绑定用户，调用 Navigation 清理 `role_menus`，在同一事务中原子清理 `user_role_bindings`、`role_permissions`、`role_menus`、硬删除角色并提升全部原绑定用户的授权版本；共享菜单和权限不删除，任一步失败整体回滚。
- 组织真正移动父级时，仅使在 `changedHierarchyRootIDs` 上持有启用非 `admin` 角色 `org_tree` 绑定的用户版本失效，与 `user_organizations` 解耦，且另一 `global` 绑定不豁免已有层级依赖。

## 接口入口

Swagger UI 的 `authorization` 标签中与角色相关的主要分为：

- 角色模板 CRUD（含 `scope_level`）。
- 角色绑定只读查询（`GET /api/admin/roles/:id/bindings`，`admin.roles.id.bindings.get`）。
- 逐人角色绑定维护（`PUT /api/admin/users/:id/role-bindings`，`admin.users.id.role-bindings.put`）。
- 角色权限分配和查询（`GET/POST /api/admin/roles/:id/permissions`）。

权限码、角色菜单、作用域角色绑定与组织数据范围的详细行为分别以 [`rbac`](../../openspec/specs/rbac/spec.md)、[`menu-management`](../../openspec/specs/menu-management/spec.md) 和 [`organization-management`](../../openspec/specs/organization-management/spec.md) OpenSpec 为准。

## 工作台集成

现有工作台路由为 `/roles`、`/roles/new`、`/roles/:id` 及 `/roles/:id/permissions`、`/roles/:id/menus`。列表需要 `admin.roles.get`（展示 `scope_level` 徽标），新建角色（`/roles/new`，模板层级默认 `scoped`，可选 `scoped` / `global`）需要 `admin.roles.post`，详情需要 `admin.roles.id.get`（`GET /api/admin/roles/:id` 的 `data` 含 `id,name,code,description,sort,status,scope_level`）；删除角色需要 `admin.roles.id.delete`（具备 `admin.roles.id.bindings.get` 时确认弹窗调用 `/bindings` 展示可见 `binding_count`、`user_count` 与 `has_unmanaged_bindings` 风险提示，并保护 `admin` 角色不可删除）。

角色详情页并列展示 2 个独立可编辑维度（「权限」「已分配菜单」，权限码分别为 `admin.roles.id.permissions.get/post`、`admin.roles.id.menus.get/post`，候选读取需 `admin.permissions.get` / `admin.menus.get`）与 1 个只读「当前角色绑定」区块（具备 `admin.roles.id.bindings.get` 时展示可见绑定明细及 `has_unmanaged_bindings` 说明；修改绑定跳转到用户详情的 `/users/:id/role-bindings`）。

保存前确认本维度的实际变化及相应旧会话失效；合法等价配置不触发失效，失败保留未提交选择。受保护 `admin` 角色只读。
