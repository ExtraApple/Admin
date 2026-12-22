# 数据权限与作用域角色绑定（Scoped RBAC）

> 本文只保留 Scoped RBAC 作用域角色绑定与按权限码求解数据范围的概念和使用边界。接口契约以本地 `http://localhost:8080/docs` 与 `http://localhost:8080/docs/openapi.json` 为准；当前行为以 [`openspec/specs/rbac/spec.md`](../../openspec/specs/rbac/spec.md) 和 [`openspec/specs/organization-management/spec.md`](../../openspec/specs/organization-management/spec.md) 为准。

## 控制平面与作用域平面

- **控制平面（API 动态权限与导航菜单）**：基于用户全部启用角色绑定去重后的角色与权限并集决定用户能否访问路由、看到哪些菜单；数据范围不能替代 API 动态权限。
- **作用域平面（按权限码求解数据范围）**：业务模块每次读写均显式传入当前操作权限码 `permCode`（空值 fail-closed 拒绝），仅合并**所绑启用角色确实拥有该 `permCode`** 的角色绑定，防止跨组织权限串联（Privilege Bleed）。
- **人事与授权解耦**：`user_organizations` 仅表达用户的人事/目录组织归属（用于组织成员目录、确定某组织下的成员集合及消息动态受众），**不再**驱动操作者自身的管理范围或组织移树失效反查。

## 角色模板层级与绑定作用域

角色模板（`roles.scope_level`）不再承载具体组织列表，仅约束该模板允许使用的绑定作用域：

| `scope_level` | 允许的 `scope_type` | 说明 |
|---|---|---|
| `global` | 仅 `global`（`organization_id = 0`） | 全局角色模板（如内置 `admin`） |
| `scoped`（默认） | `global`、`self`、`org`、`org_tree` | 作用域角色模板（如内置 `user` 及常规业务角色） |

具体授权关系保存在四元组表 `user_role_bindings(user_id, role_id, scope_type, organization_id)` 中，受数据库 `CHECK` 约束与唯一索引保护：

| `scope_type` | `organization_id` 约束 | 含义 |
|---|---|---|
| `global` | 必须为 `0` | 全局数据范围（全部组织与全部用户） |
| `self` | 必须为 `0` | 仅操作者本人；组织范围为空 |
| `org` | 必须 `> 0` | 仅限指定单个组织（不覆盖其下级子组织） |
| `org_tree` | 必须 `> 0` | 指定组织及其全部后代子组织 |

- 仅当用户持有启用且 `roles.code = "admin"`、`scope_type = "global"`、`organization_id = 0` 的绑定时，才具备全局超级管理员短路能力（`All = true`）。停用 `admin` 角色仅保留受保护身份，不授予运行时权限。
- 当操作者在指定 `permCode` 下没有任何匹配的启用角色绑定时，求解结果为空作用域（不隐式附带本人）。
- `Resolve*ManageScope` 等管理写路径使用显式 current-read 范围能力，在事务锁内复核当前绑定与父图；普通认证、目录与授权上下文继续使用快照读取。

## 委派上限与组织生命周期约束

- **逐人角色绑定写入（`PUT /api/admin/users/:id/role-bindings`）**：
  - **Scope Ceiling**：非全局管理员仅能授予 `scoped` 模板的 `org` / `org_tree` 绑定，且目标组织须在自身 `admin.users.id.role-bindings.put` 管辖范围内；授予 `org_tree` 时目标组织必须位于自身 `treeOrgSet` 内（仅有单组织 `org` 权限不得授予 `org_tree`，即使目标组织当前无子节点）；非全局管理员不得授予 `global` 或 `self`。
  - **Grant Ceiling**：非全局管理员授予目标角色 `R` 于作用域 `S` 时，操作者必须对 `R` 拥有的每一项权限码都在作用域 `S` 上具备不弱于 `S` 的能力，否则返回 `403 AUTHZ_PERMISSION_DENIED`。
  - **范围外保留**：目标用户位于操作者不可管辖范围内的既有绑定在提交时原样保留、零写库；提交空 `bindings: []` 仅清空可管辖绑定；等价提交不提升 `access_version`。
- **阻断组织删除**：只要 `user_role_bindings` 中仍有指向目标组织的现存 `org` 或 `org_tree` 绑定（即使角色已停用），`DELETE /api/admin/organizations/:id` 均返回 `409 ORG_CONFLICT`。
- **组织父边移动失效**：真正修改 `parent_id` 时，基于锁定当前父图计算旧/新父级祖先链对称差（`changedHierarchyRootIDs`），仅使持有对应根 `org_tree` 绑定的启用非 `admin` 用户授权版本失效；`org`/`self`/`global` 绑定及纯人事成员变化不触发该层级失效，详见 [组织拓扑写入与部署切换](organization-management.md#组织拓扑写入与部署切换)。

## 生效资源

当前按精确操作权限码应用数据范围的主要领域包括：

- 管理员用户列表、详情及用户管理操作（`admin.users.*`、`admin.deleted-users.get`）。
- 组织单位列表、组织树、组织成员查询与逐人组织归属维护（`admin.organizations.*`、`admin.users.id.organizations.put`）。
- 授权总览与风险清单（`admin.authorization.overview.get`、`admin.authorization.risks.get`）及角色绑定只读查询（`admin.roles.id.bindings.get`）。
- 内部消息公告、消息分类与公告撤销（`admin.messages.*`）；消息模块严格复用 `Authorization` 求解结果，不得对 `OrganizationScope` 做重复子树展开，以保证单组织 `org` 绑定精确隔离。

组织树查询会保留可见节点所需的定位祖先（`manageable = false`）。普通托管文件（`purpose = managed_file`）不参与组织数据范围过滤，见 [`openspec/specs/file-access-contract/spec.md`](../../openspec/specs/file-access-contract/spec.md)。

## 并发加锁顺序与工程不变量

### 数据库与接口硬约束

- **表约束与索引**：`roles.scope_level` 具 `CHECK (scope_level IN ('global','scoped'))`；`user_role_bindings` 具唯一索引 `uk_user_role_binding(user_id, role_id, scope_type, organization_id)`、检索索引 `idx_urb_user_role` / `idx_urb_role_user` / `idx_urb_org_scope` 及 `CHECK ((scope_type IN ('global','self') AND organization_id = 0) OR (scope_type IN ('org','org_tree') AND organization_id > 0))`。严禁恢复已退役的 `roles.data_scope`、`user_roles`、`role_data_scopes` 与旧路由 `roles/:id/{data-scope,users}`、`users/:id/roles`。
- **读/写判定同源**：`UserBindingViews`（读）与 `SetUserRoleBindings`（写）必须共用 `canManageBinding` 与 `buildGrantCtx` 规则；`treeOrgSet` 与 `orgSet` 分开维护，防止叶子组织的单组织 `org` 权限被误判满足 `org_tree`。
- **禁止调用方二次展开子树**：`Authorization` 是 `org_tree` 的唯一展开点；`messaging` 等调用方拿到 `OrganizationScope.OrganizationIDs` 后**严禁**再调用 `organizations.DescendantIDs`，否则会把单组织 `org` 绑定提权为 `org_tree`。
- **审计分类对齐**：`internal/audit/service.go` `Classify` 必须将 `PUT /api/admin/users/:id/role-bindings` 与 `roles/*/{permissions,menus}` 写操作归类为 `AuditCategoryPermission`，`GET /api/admin/roles/:id/bindings` 保持 `AuditCategoryDataAccess`。

### InnoDB 规范无死锁加锁顺序（CRITICAL）

全仓涉及组织、授权版本、用户、角色与绑定的写事务，必须严格按以下顺序加锁，防止 InnoDB 反向锁死锁：

```text
organizations（WithLockedHierarchy / LockOrganizationParents）
→ user_access_versions（Ensure / LockExisting）
→ users（按 ID 升序）
→ roles（按 role_id 升序）
→ user_role_bindings（FOR UPDATE 漂移复核）
```

- 任何 current-read 作用域查询（`current == true`）必须先经 `lockUserBindingTargets` 按升序锁 `roles`，再执行 `CurrentBindingsForUser`（`FOR UPDATE`），严禁倒序。
- Identity 管理写（`UpdateByAdmin` / `Delete` / `ToggleStatus` / `Kick` / `Restore` / `Anonymize`）必须在读取受管作用域前，经 `WithLockedHierarchy -> versions.LockExisting -> ProtectedUserIDs` 按规范序加锁。
- `internal/app/organization.go` 须同时把 `LockOrgRefs` 与 `DependentUserIDs` 返回的 `authapplication.CodeConflict` 映射为 `organization.CodeConflict`（`409 ORG_CONFLICT`）。

### 校验与错误码速查矩阵

| 场景 | HTTP | 错误码 / 字段错误 |
| --- | --- | --- |
| `bindings` 缺失或嵌套字段非法 | `422` | `AUTHZ_VALIDATION_INVALID`（`field: "bindings"`，`AUTHZ_BINDINGS_INVALID`） |
| `expected_access_version <= 0` 或缺失 | `422` | `AUTHZ_VALIDATION_INVALID`（`field: "expected_access_version"`，`AUTHZ_ACCESS_VERSION_INVALID`） |
| 空 `permCode`、非法 `scope_level`/`scope_type`、`global` 模板配非 `global` 作用域、不存在的 `role_id` 或 `organization_id` | `422` | `AUTHZ_VALIDATION_INVALID` |
| 目标为本人、目标用户不存在或已软删除 | `422` | `AUTHZ_INVALID_USER` |
| 目标用户越出操作者范围、违反 Scope Ceiling（含 `org` 授 `org_tree`、非超管授 `global`/`self` 或 `global` 模板）或违反 Grant Ceiling | `403` | `AUTHZ_PERMISSION_DENIED` |
| 目标为受保护用户、写入含 `admin` 角色、`expected_access_version` 过期、`UpdateRole` 从 `scoped -> global` 时存在非 `global` 绑定、`lockUserBindingTargets` 并发漂移 | `409` | `AUTHZ_CONFLICT`（经 `organization` 适配为 `ORG_CONFLICT`） |
| 删除仍被 `user_role_bindings` 的 `org` / `org_tree` 行引用的组织 | `409` | `ORG_CONFLICT` |

## 验证入口

### 自动化回归门禁

修改本子系统后必跑：

```powershell
go test ./testsupport -run TestArchitecture -count=1
go test ./internal/authorization/... ./internal/identity/... ./internal/organization/... ./internal/messaging/... ./internal/audit/... ./internal/app/... -count=1
go test -tags=mysql_integration -run '^$' ./...
```

涉及真实 InnoDB 锁序或约束变更时，须补跑隔离 MySQL 门禁 `testsupport/testutil/run-mysql-gate.ps1`。核心回归断言须覆盖：四模块防跨组织权限串位、叶子组织 `org` 禁授 `org_tree` 与 Grant Ceiling 403 拦截、SQLite 触发器证明保留的范围外绑定零改写、`scoped -> global` 409 拦截、删组织 409 阻断、移树仅失效 `org_tree` 绑定及 `audit.Classify` 归类校验。

### 手工链路验证

使用 Swagger UI 或工作台完成以下顺序：

```text
创建组织单位
→ 绑定组织成员（人事归属）
→ 创建非 admin 角色模板（设置 scope_level）并分配权限与菜单
→ 通过 PUT /api/admin/users/:id/role-bindings 绑定角色、作用域与目标组织
→ 重新登录
→ 分别检查用户、组织、公告/消息分类与授权总览查询及委派边界结果
```
