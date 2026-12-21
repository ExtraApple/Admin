# 迁移至按权限码求解的作用域角色绑定（Scoped RBAC）

## 状态

已接受并完成后端架构切换（Clean Cutover）。

本决策确立 `user_role_bindings` 四元组角色绑定模型与按权限码求解的数据作用域机制，承接 [ADR 0012](0012-user-oriented-membership-management.md) 的面向用户关系管理方向与 [ADR 0013](0013-authorization-overview-as-scope-aware-read-model.md) 的作用域感知授权总览，并在开发演进阶段沿用 [ADR 0002](0002-development-database-evolution-with-automigrate-and-seed.md) 的 AutoMigrate 与幂等 Seed 策略；不重写既有 ADR 的历史事实。

## 背景

既有授权体系将 `data_scope` 绑定在 `roles` 模板上、将组织数据范围隐式耦合到操作者本人的 `user_organizations` 成员关系上，并在所有模块间复用与权限码无关的全局最大 `OrganizationScope` / `UserScope`。随着多组织精细授权诉求出现，这一模型暴露出四类结构性缺陷：

1. **跨组织权限串联（Privilege Bleed）**：当同一用户同时持有「A 部门管理角色」与「B 部门只读角色」时，角色间权限与数据范围在会话内无隔离地取笛卡尔并集，导致其在 A 部门的写权限泄漏至 B 部门。
2. **角色模板与组织实例耦合**：为不同部门授予相同职能却不同数据范围时，被迫复制出大量按部门命名的 `custom` 角色及 `role_data_scopes` 关联行，破坏「角色即职能权限模板」的语义边界。
3. **组织归属与管理作用域混同**：业务上某用户可归属于部门 A 但受委派管理部门 B（或管理某子树而不作为其人事成员）；旧模型把 `org` / `org_and_children` 锚定到 `user_organizations`，无法表达「人事归属 ≠ 授权管辖」。
4. **委派越权缺少边界（No Grant / Scope Ceiling）**：缺少对子管理员授予角色绑定的作用域上限与权限上限校验，难以在保留受控范围外绑定的前提下安全开放分层授权。

需要在不引入外部授权基础设施（保持单体低复杂度与事务强一致）的前提下，彻底切换为 Scoped RBAC 模型。

## 决策

### 1. 角色模板纯化与四元组 `user_role_bindings`

- **`roles` 表**：移除 `data_scope` 字段，新增 `scope_level`（`global` / `scoped`，默认 `scoped`，数据库 `CHECK` 约束 `ck_roles_scope_level`），仅描述角色模板是否允许绑定在非全局作用域（`global` 模板只能以 `(global, 0)` 绑定；`scoped` 模板允许以 `global` / `self` / `org` / `org_tree` 绑定）。内置 `admin` 为 `global`，内置 `user` 为 `scoped`。
- **移除 `user_roles` 与 `role_data_scopes`**：由新表 `user_role_bindings(user_id, role_id, scope_type, organization_id)` 替代。建立四元组唯一索引 `uk_user_role_binding(user_id, role_id, scope_type, organization_id)` 及高频检索索引 `idx_urb_user_role`、`idx_urb_role_user`、`idx_urb_org_scope`，并由数据库 `CHECK` 约束 `ck_urb_scope_org` 强制不变量：
  - `scope_type IN ('global', 'self')` 时 `organization_id = 0`；
  - `scope_type IN ('org', 'org_tree')` 时 `organization_id > 0`。
- **受保护角色判定收紧**：仅当用户持有启用且 `code == "admin"` 且 `(scope_type == 'global', organization_id == 0)` 的绑定时，视为全局超级管理员（`IsGlobalAdmin`）。

### 2. 按权限码（Per-Permission）求解数据作用域

`Authorization.Service` 的四个作用域求解方法均显式接收操作对应的 `permCode`（空串返回 `422 AUTHZ_VALIDATION_INVALID`）：

- `ResolveOrgScope(ctx, principal, permCode)` / `ResolveOrgManageScope(ctx, principal, permCode)`
- `ResolveUserScope(ctx, principal, permCode)` / `ResolveUserManageScope(ctx, principal, permCode)`

求解规则如下：

1. 若操作者持有活跃 `admin(global, 0)` 绑定，直接短路返回全量作用域（`All = true`）。
2. 否则仅筛选**所绑启用角色确实拥有该 `permCode`** 的绑定集合 `matched`：
   - `matched` 为空时返回空作用域（不再隐式附带操作者本人，防止跨能力/跨组织串联）；
   - `matched` 含 `global` 时返回全量作用域；
   - `org` 直接加入 `organization_id`；`org_tree` 一次性批量展开 `DescendantIDs(treeRoots)` 并合并（调用方如 Messaging 不得再次对 `OrganizationScope` 做重复子树展开，确保单组织 `org` 绑定精确隔离）；
   - 用户作用域由匹配 `orgIDs` 下的组织成员组成，并在存在任意匹配绑定（含 `self`）时并入操作者自身。
3. 各业务模块（Identity、Organization、Messaging、Authorization Overview）在每次读写入口显式传入对应精确权限码（如 `admin.users.get`、`admin.organizations.tree.get`、`admin.messages.category.manage`、`admin.authorization.overview.get`）。

### 3. 角色绑定写入：Scope Ceiling + Grant Ceiling 与范围外保留

- 退役旧的 5 个角色成员与角色数据范围端点（`roles/:id/data-scope` GET/POST、`roles/:id/users` GET/POST、`users/:id/roles` PUT），新增：
  - `PUT /api/admin/users/:id/role-bindings`（`admin.users.id.role-bindings.put`）：支持幂等增量 diff 与 `expected_access_version` CAS 校验；
  - `GET /api/admin/roles/:id/bindings`（`admin.roles.id.bindings.get`）：按操作者作用域裁剪返回角色绑定视图及 `has_unmanaged_bindings`。
- 委派边界校验在事务内一次性加载权限事实并在内存完成（无 N+1 查询）：
  - **Scope Ceiling**：非全局管理员仅能增删其对 `admin.users.id.role-bindings.put` 拥有管辖权的绑定；对 `org_tree` 绑定要求目标组织位于操作者的 `treeOrgSet` 内（仅有叶子/单节点 `org` 权限的管理员不能授予 `org_tree`，哪怕该组织当前无子节点）；`global` / `self` 需全局管辖权限。
  - **Grant Ceiling**：非全局管理员授予目标角色 `R` 于作用域 `S` 时，操作者必须对 `R` 拥有的每一项权限码都在作用域 `S` 上具备不弱于 `S` 的能力，防止通过委派提权。
  - **范围外保留（Unmanaged Retention）**：目标用户原有但在操作者 `canManageBinding` 范围之外的绑定（例如另一部门的绑定或超出操作者权限上限的绑定）在提交时保持原样不被删除；提交 `"bindings": []` 仅清空操作者可管辖范围内的绑定。

### 4. 全局无死锁加锁顺序与组织层级联动

为消除 MySQL InnoDB 并发事务在 `roles` 与 `user_role_bindings` 之间的反向锁死锁，全仓写路径严格遵守统一加锁顺序：

> **`organizations`（层级锁） → `user_access_versions`（目标用户） → `users`（升序 ID） → `roles`（升序 `role_id`） → `user_role_bindings`（`FOR UPDATE` 复核）**

- `SetUserRoleBindings` 采用两段式 `lockUserBindingTargets`：先无锁收集涉及的 `role_id` 并按升序 `LockRole`，再 `LockUserBindings`（`FOR UPDATE`）复核绑定集合未并发漂移，若有漂移立即返回 `409 AUTHZ_CONFLICT`。
- `UpdateRole` 在 `scoped -> global` 降级收缩前，在 `LockRole` 后检查 `HasNonGlobalBinding`（`FOR UPDATE`），存在非全局绑定时返回 `409 AUTHZ_CONFLICT`。
- `Organization.DeleteUnit` 通过 `LockOrgRefs` 检查现存 `org` / `org_tree` 角色绑定引用，存在绑定时阻断删除（`409 ORG_CONFLICT`）。
- `Organization.UpdateUnit` 移动子树时，`DependentUserIDs` 仅查询 `user_role_bindings` 中的 `org_tree` 绑定并推进受影响用户的 `user_access_versions`，彻底与 `user_organizations` 解耦。

### 5. Clean Cutover 演进与字典更新

依据 [ADR 0002](0002-development-database-evolution-with-automigrate-and-seed.md)，本项目处于开发演进期，直接执行 Clean Cutover：删除旧表模型、旧路由与旧 `data_scope` 字典，新增 `binding_scope`（`global` / `self` / `org` / `org_tree`）与 `role_scope_level`（`global` / `scoped`）字典 Seed，不保留双写兼容层或旧接口别名。

## 替代方案

- **引入外部 ReBAC 引擎（如 OpenFGA / SpiceDB / Casbin 外部存储）**：虽可表达任意细粒度对象关系图，但会引入独立部署服务、跨存储双写一致性难题与额外运维复杂度。本系统核心需求是「组织树 + 角色模板 + 权限码」三者交集的强一致事务授权，利用现有 MySQL 关系表与事务锁序即可在单事务内同时完成 CAS 版本推进与委派边界校验，复杂度与延迟显著更低，故不采用。
- **保留 `user_roles` 并在其上扩展新列，或新旧表双写过渡**：会导致历史代码、Seed、鉴权读路径与测试长期维护两套并存心智模型，增加状态漂移风险；在当前开发阶段 Clean Cutover 成本最低且架构最干净，故不采用。
- **在业务调用方保留额外 `DescendantIDs` 展开兜底**：会直接破坏单组织 `org` 绑定与子树 `org_tree` 绑定的隔离语义（使单组织管理员意外覆盖子组织），故明确收归 `Authorization` 单一事实源求解，并移除调用方重复展开。

## 后果

- **收益**：
  - 彻底消除跨组织权限串联；同一用户在不同组织可安全持有不同职能角色；
  - 角色数量不再随组织膨胀，组织归属与授权管辖彻底解耦；
  - 委派授权具备完整的 Scope Ceiling + Grant Ceiling 护栏与范围外绑定保留语义；
  - 所有跨表写事务共享统一加锁顺序，避免 InnoDB 锁反转死锁。
- **代价与约束**：
  - 所有受作用域控制的读写路径与测试夹具必须显式声明精确 `permCode`；未授对应权限码的非超管角色在求解时将得到空作用域而非隐式 `self`；
  - 既有开发环境数据库需按开发期重建/重新初始化表结构以移除旧表并应用新约束；
  - 前端用户/角色/权限总览页面需同步切换至 `role_bindings`、`scope_level`、`scope_mode` 与新端点契约（由配套前端任务承接）。

## 关联记录

- [ADR 0002](0002-development-database-evolution-with-automigrate-and-seed.md)：开发阶段 AutoMigrate 与幂等 Seed 演进策略。
- [ADR 0004](0004-authorization-owns-access-version-storage.md)：`user_access_versions` 所有权与版本递增机制。
- [ADR 0006](0006-modular-layered-monolith-contracts-and-composition-root.md)：分层单体模块契约与组合根边界。
- [ADR 0012](0012-user-oriented-membership-management.md)：面向用户的关系维护方向与共享访问版本并发控制。
- [ADR 0013](0013-authorization-overview-as-scope-aware-read-model.md)：授权总览作为作用域感知只读模型。
- [ADR 0016](0016-thin-composition-root-and-module-evolution-ownership.md)：薄组合根约束与模块数据演进所有权。
