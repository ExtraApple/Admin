package application

import (
	"context"

	"admin/internal/apimetadata/domain"
)

type TransactionRunner interface {
	Run(context.Context, func(context.Context) error) error
}

// PermissionReferenceLocker stabilizes permission-code cleanup while a new API
// reference is inserted. It never creates or repairs a permission resource.
type PermissionReferenceLocker interface {
	LockPermissions(context.Context, []string) error
}

type PermSyncTarget struct {
	API   domain.API
	Code  string
	Clear bool
}

type BoundMenu struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type AlignTarget struct {
	API            domain.API
	NeedAuth       int
	PermissionCode string
}

type PermissionCoordinator interface {
	WithAPIPermissionSync(context.Context, []PermSyncTarget, func(context.Context) error) error
	ExistingPermissionCodes(context.Context, []string, bool) ([]string, error)
	ChangeAPIPermissionCode(context.Context, uint, string, func(context.Context) error) error
	DeleteAPI(context.Context, uint, func(context.Context) error) error
	ChangeAPICodeGuarded(context.Context, uint, string, func(context.Context) error, func(context.Context) error) error
	EnsureAPIPermission(context.Context, domain.API) (bool, error)
	GenerateMenuButton(context.Context, uint, uint, string, int) (Button, error)
	ValidateMenuButtonParent(context.Context, uint) error
	CreateButtonGuarded(context.Context, uint, uint, string, int, func(context.Context) error) (Button, error)
	MenuBindingsByAPIs(context.Context, []uint) (map[uint][]BoundMenu, error)
	AlignAPIs(context.Context, []AlignTarget, func(context.Context) error, func(context.Context, []AlignTarget) error) ([]string, error)
	PruneAPIs(context.Context, []uint, func(context.Context) error, func(context.Context, []uint) error) ([]string, error)
}
