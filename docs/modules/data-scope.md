# 数据权限与作用域角色绑定（Scoped RBAC）

> 本文只保留 Scoped RBAC 作用域角色绑定与按权限码求解数据范围的概念和使用边界。接口契约以本地 `http://localhost:8080/docs` 与 `http://localhost:8080/docs/openapi.json` 为准；当前行为以 [`openspec/specs/rbac/spec.md`](../../openspec/specs/rbac/spec.md) 和 [`openspec/specs/organization-management/spec.md`](../../openspec/specs/organization-management/spec.md) 为准，架构取舍见 [ADR 0017](../adr/0017-scoped-rbac-role-bindings.md)。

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

## 验证入口

使用 Swagger UI 或工作台完成以下顺序：

```text
创建组织单位
→ 绑定组织成员（人事归属）
→ 创建非 admin 角色模板（设置 scope_level）并分配权限与菜单
→ 通过 PUT /api/admin/users/:id/role-bindings 绑定角色、作用域与目标组织
→ 重新登录
→ 分别检查用户、组织、公告/消息分类与授权总览查询及委派边界结果
```
