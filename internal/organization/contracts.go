package organization

import (
	"context"

	identitydomain "admin/internal/identity/domain"
)

type OrganizationScope struct {
	All             bool
	OrganizationIDs []uint
}

const (
	PermOrgList     = "admin.organizations.get"
	PermOrgTree     = "admin.organizations.tree.get"
	PermOrgCreate   = "admin.organizations.post"
	PermOrgUpdate   = "admin.organizations.id.put"
	PermOrgDelete   = "admin.organizations.id.delete"
	PermOrgUsersSet = "admin.organizations.id.users.post"
	PermOrgUsersGet = "admin.organizations.id.users.get"
	PermUserOrgsPut = "admin.users.id.organizations.put"
)

type VisibilityProvider interface {
	Scope(context.Context, uint, string) (OrganizationScope, error)
	CurrentScope(context.Context, uint, string) (OrganizationScope, error)
}

type UserDirectory interface {
	ListUsersByIDs(context.Context, []uint) ([]identitydomain.DirectoryUser, error)
}

type AccessVersionInvalidator interface {
	Increment(context.Context, []uint) error
}

// OrganizationReferencePolicy joins the caller's hierarchy-locked transaction.
// It locks current operator/member and role dependencies before scope checks.
type OrganizationReferencePolicy interface {
	LockOrgRefs(context.Context, uint, uint, []uint) (bool, error)
}

// HierarchyDependencyReader joins the caller's hierarchy-locked transaction and
// returns current users whose role/member roots depend on the changed hierarchy.
type HierarchyDependencyReader interface {
	DependentUserIDs(context.Context, []uint) ([]uint, error)
}

type TransactionRunner interface {
	Run(context.Context, func(context.Context) error) error
}
