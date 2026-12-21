package httpadapter

import (
	"net/http"
	"reflect"

	"admin/internal/authorization/application"
	"admin/internal/routecatalog"
)

// Routes returns the complete Authorization-owned RBAC HTTP surface.
func Routes(service *application.Service, routeSource application.RoutePermissionSource) []routecatalog.Descriptor {
	handler := &Handler{service: service, routes: routeSource}
	overview := authRoute(http.MethodGet, "/api/admin/authorization-overview", "Get Authorization Overview", "admin.authorization.overview.get", handler.getAuthorizationOverview, nil, authorizationOverviewResponse{})
	risks := authRoute(http.MethodGet, "/api/admin/authorization-risks", "List Authorization Risks", "admin.authorization.risks.get", handler.listAuthorizationRisks, nil, authorizationRiskPageResponse{})
	risks.OpenAPI.QuerySchema = reflect.TypeOf(authorizationRiskListQuery{})
	roleUpdate := authRoute(http.MethodPut, "/api/admin/roles/:id", "Update Role", "admin.roles.id.put", handler.updateRole, updateRoleRequest{}, roleResponse{})
	roleUpdate.OpenAPI.Description = "未提交的字段保持原值；显式空字符串清空 description，name、code、scope_level 不得为空。JSON null 表示未提交。scope_level 由 scoped 改为 global 时，若仍存在非 global 角色绑定则返回 409 AUTHZ_CONFLICT。完成保护、唯一性及当前事实校验后，合法同值不提升授权版本；真实变化原子失效，空更新仍拒绝。"
	permissionUpdate := authRoute(http.MethodPut, "/api/admin/permissions/:id", "Update Permission", "admin.permissions.id.put", handler.updatePermission, updatePermissionRequest{}, permissionResponse{})
	permissionUpdate.OpenAPI.Description = "未提交的字段保持原值；显式空字符串清空 group 标签，不删除权限或分组资源。name 不得为空，权限码仍不可修改。JSON null 沿既有解析表示未提交。"
	rolePermissions := authRoute(http.MethodPost, "/api/admin/roles/:id/permissions", "Assign Role Permissions", "admin.roles.id.permissions.post", handler.assignPermissions, assignPermissionsRequest{}, nil)
	rolePermissions.OpenAPI.Description = "先校验角色保护及全部原始权限ID，再去重比较实际配置；等价集合成功且不重建关联、不提升版本。真实关系变化仍在同一事务处理角色用户版本。"
	roleBindings := authRoute(http.MethodGet, "/api/admin/roles/:id/bindings", "List Role Bindings", "admin.roles.id.bindings.get", handler.listRoleBindings, nil, roleBindingsResponse{})
	roleBindings.OpenAPI.Description = "按操作者在 admin.roles.id.bindings.get 上的用户与组织作用域返回该角色的可见绑定明细、绑定数与用户数；范围外或已删除用户绑定不泄露详情，并通过 has_unmanaged_bindings 提示存在不可见绑定。"
	userBindings := authRoute(http.MethodPut, "/api/admin/users/:id/role-bindings", "Set User Role Bindings", "admin.users.id.role-bindings.put", handler.setUserRoleBindings, setUserBindingsRequest{}, accessVersionResponse{})
	userBindings.OpenAPI.Description = "按组织层级→授权版本→用户→角色→绑定的顺序加锁，校验 expected_access_version、目标保护、模板层级、Scope Ceiling 与 Grant Ceiling。仅替换操作者可管辖绑定集合，范围外或不可管辖绑定原样保留不写库；合法等价集合返回当前 access_version 不提升版本，真实差量变化仅提升目标版本一次。"
	return []routecatalog.Descriptor{
		overview,
		risks,
		authRoute(http.MethodGet, "/api/admin/roles", "List Roles", "admin.roles.get", handler.listRoles, nil, roleListResponse{}),
		authRoute(http.MethodGet, "/api/admin/roles/:id", "Get Role", "admin.roles.id.get", handler.getRole, nil, roleResponse{}),
		userBindings,
		authRoute(http.MethodPost, "/api/admin/roles", "Create Role", "admin.roles.post", handler.createRole, createRoleRequest{}, roleResponse{}),
		roleUpdate,
		authRoute(http.MethodDelete, "/api/admin/roles/:id", "Delete Role", "admin.roles.id.delete", handler.deleteRole, nil, nil),
		roleBindings,
		authRoute(http.MethodGet, "/api/admin/permissions", "List Permissions", "admin.permissions.get", handler.listPermissions, nil, permissionListResponse{}),
		authRoute(http.MethodPost, "/api/admin/permissions", "Create Permission", "admin.permissions.post", handler.createPermission, createPermissionRequest{}, permissionResponse{}),
		permissionUpdate,
		authRoute(http.MethodDelete, "/api/admin/permissions/:id", "Delete Permission", "admin.permissions.id.delete", handler.deletePermission, nil, nil),
		authRoute(http.MethodGet, "/api/admin/permission-codes", "List Permission Codes", "admin.permission-codes.get", handler.permissionCodes, nil, codesResponse{}),
		authRoute(http.MethodPost, "/api/admin/permissions/sync", "Sync Route Permissions", "admin.permissions.sync.post", handler.syncPermissions, nil, syncResponse{}),
		rolePermissions,
		authRoute(http.MethodGet, "/api/admin/roles/:id/permissions", "List Role Permissions", "admin.roles.id.permissions.get", handler.rolePermissions, nil, permissionListEnvelope{}),
		authRoute(http.MethodGet, "/api/admin/permission-groups", "List Permission Groups", "admin.permission-groups.get", handler.listGroups, nil, groupListResponse{}),
		authRoute(http.MethodPost, "/api/admin/permission-groups", "Create Permission Group", "admin.permission-groups.post", handler.createGroup, createGroupRequest{}, groupResponse{}),
		authRoute(http.MethodPut, "/api/admin/permission-groups/:id", "Update Permission Group", "admin.permission-groups.id.put", handler.updateGroup, updateGroupRequest{}, groupResponse{}),
		authRoute(http.MethodDelete, "/api/admin/permission-groups/:id", "Delete Permission Group", "admin.permission-groups.id.delete", handler.deleteGroup, nil, nil),
	}
}
