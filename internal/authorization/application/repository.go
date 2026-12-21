package application

import (
	"context"
	"errors"

	"admin/internal/authorization/domain"
)

var ErrNotFound = errors.New("authorization record not found")

type UserBindingSummary struct {
	UserID         uint
	RoleID         uint
	RoleCode       string
	RoleName       string
	RoleStatus     int
	RoleScopeLevel domain.ScopeLevel
	ScopeType      domain.BindingScope
	OrganizationID uint
}

// ActiveBinding pairs a role binding row with its enabled role metadata.
type ActiveBinding struct {
	Binding domain.RoleBinding
	Role    domain.Role
}

// RoleCatalogReader is a narrow read-only facet for listing selectable enabled
// roles and resolving historical role names without row locking.
type RoleCatalogReader interface {
	ListEnabledRoles(context.Context) ([]domain.Role, error)
	ListRolesByIDs(context.Context, []uint) ([]domain.Role, error)
}
type Repository interface {
	ListRoles(context.Context, int, int) ([]domain.Role, int64, error)
	FindRole(context.Context, uint) (domain.Role, error)
	LockRole(context.Context, uint) (domain.Role, error)
	// LockRoles locks existing, nondeleted metadata in ascending role ID order,
	// including disabled roles. Missing/deleted candidates are omitted.
	LockRoles(context.Context, []uint) ([]domain.Role, error)
	RoleNameExists(context.Context, string, uint) (bool, error)
	RoleCodeExists(context.Context, string, uint) (bool, error)
	CreateRole(context.Context, *domain.Role) error
	UpdateRole(context.Context, domain.Role) error
	DeleteRole(context.Context, uint) error
	// Relationship ID reads return the complete sorted, unique stored set.
	UserIDsByRole(context.Context, uint) ([]uint, error)
	RoleIDsByUser(context.Context, uint) ([]uint, error)
	BindingsForUser(context.Context, uint) ([]ActiveBinding, error)
	CurrentBindingsForUser(context.Context, uint) ([]ActiveBinding, error)
	RawUserBindings(context.Context, []uint) ([]domain.RoleBinding, error)
	LockUserBindings(context.Context, []uint) ([]domain.RoleBinding, error)
	// ApplyBindingChanges writes only normalized additions and removals; retained rows are untouched.
	ApplyBindingChanges(context.Context, uint, []domain.RoleBinding, []domain.RoleBinding) error
	DeleteUserBindings(context.Context, uint) error
	HasNonGlobalBinding(context.Context, uint) (bool, error)
	OrgRefBindings(context.Context, uint, bool) ([]domain.RoleBinding, error)
	OrgTreeRefBindings(context.Context, []uint, bool) ([]domain.RoleBinding, error)
	RoleBindings(context.Context, uint) ([]domain.RoleBinding, error)
	UserBindingSummaries(context.Context, []uint) ([]UserBindingSummary, error)
	RolesForUser(context.Context, uint) ([]domain.Role, error)
	RolePermissionFacts(context.Context, []uint) ([]RolePermissionFact, error)

	ListPermissions(context.Context, int, int) ([]domain.Permission, int64, error)
	FindPermission(context.Context, uint) (domain.Permission, error)
	LockPermission(context.Context, uint) (domain.Permission, error)
	PermissionCodeExists(context.Context, string) (bool, error)
	CreatePermission(context.Context, *domain.Permission) error
	UpdatePermission(context.Context, domain.Permission) error
	DeletePermission(context.Context, uint) error
	RoleIDsByPermission(context.Context, uint) ([]uint, error)
	ReplaceRolePermissions(context.Context, uint, []uint) error
	CurrentRolePermissionIDs(context.Context, uint) ([]uint, error)
	PermissionsByRole(context.Context, uint) ([]domain.Permission, error)
	PermissionCodesForUser(context.Context, uint) ([]string, error)
	AllPermissionCodes(context.Context) ([]string, error)

	ListPermissionGroups(context.Context, int, int) ([]domain.PermissionGroup, int64, error)
	FindPermissionGroup(context.Context, uint) (domain.PermissionGroup, error)
	GroupNameExists(context.Context, string, uint) (bool, error)
	CreatePermissionGroup(context.Context, *domain.PermissionGroup) error
	UpdatePermissionGroup(context.Context, domain.PermissionGroup) error
	DeletePermissionGroup(context.Context, uint) error
}
