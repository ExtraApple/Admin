package domain

type Role struct {
	ID          uint
	Name        string
	Code        string
	Description string
	Sort        int
	Status      int
	ScopeLevel  ScopeLevel
}

type Permission struct {
	ID    uint
	Name  string
	Code  PermissionCode
	Group string
	Sort  int
}

type PermissionGroup struct {
	ID   uint
	Name string
	Sort int
}

type RoleBinding struct {
	UserID         uint
	RoleID         uint
	ScopeType      BindingScope
	OrganizationID uint
}

type RouteFact struct {
	Method         string
	Path           string
	PermissionCode string
	Public         bool
}
