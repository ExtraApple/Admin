package gormadapter

import (
	"time"

	"gorm.io/gorm"
)

type Role struct {
	gorm.Model
	Name        string `gorm:"type:varchar(50);not null;uniqueIndex;comment:角色名称"`
	Code        string `gorm:"type:varchar(50);not null;uniqueIndex;comment:角色编码"`
	Description string `gorm:"type:varchar(255);comment:角色描述"`
	Sort        int    `gorm:"type:int;default:0;comment:排序"`
	Status      int    `gorm:"type:tinyint;default:1;comment:状态 1启用 0禁用"`
	ScopeLevel  string `gorm:"type:varchar(24);not null;default:scoped;check:ck_roles_scope_level,scope_level IN ('global','scoped');comment:角色模板层级 global/scoped"`
}

type UserRoleBinding struct {
	ID             uint      `gorm:"primaryKey"`
	UserID         uint      `gorm:"not null;uniqueIndex:uk_user_role_binding,priority:1;index:idx_urb_user_role,priority:1;index:idx_urb_role_user,priority:2;comment:用户ID"`
	RoleID         uint      `gorm:"not null;uniqueIndex:uk_user_role_binding,priority:2;index:idx_urb_user_role,priority:2;index:idx_urb_role_user,priority:1;comment:角色ID"`
	ScopeType      string    `gorm:"type:varchar(24);not null;uniqueIndex:uk_user_role_binding,priority:3;index:idx_urb_org_scope,priority:2;check:ck_urb_scope_org,(scope_type IN ('global','self') AND organization_id = 0) OR (scope_type IN ('org','org_tree') AND organization_id > 0);comment:绑定作用域 global/self/org/org_tree"`
	OrganizationID uint      `gorm:"not null;default:0;uniqueIndex:uk_user_role_binding,priority:4;index:idx_urb_org_scope,priority:1;comment:组织ID(global/self为0)"`
	CreatedAt      time.Time `gorm:"comment:创建时间"`
	UpdatedAt      time.Time `gorm:"comment:更新时间"`
}

type Permission struct {
	gorm.Model
	Name  string `gorm:"type:varchar(100);not null;comment:权限名称"`
	Code  string `gorm:"type:varchar(100);not null;uniqueIndex;comment:权限码"`
	Group string `gorm:"type:varchar(50);comment:权限分组"`
	Sort  int    `gorm:"type:int;default:0;comment:排序"`
}

type RolePermission struct {
	RoleID       uint `gorm:"primaryKey;comment:角色ID"`
	PermissionID uint `gorm:"primaryKey;comment:权限ID"`
}

type PermissionGroup struct {
	gorm.Model
	Name string `gorm:"type:varchar(50);not null;uniqueIndex;comment:分组名称"`
	Sort int    `gorm:"type:int;default:0;comment:排序"`
}

type UserAccessVersion struct {
	UserID    uint      `gorm:"primaryKey;comment:用户ID"`
	Version   int       `gorm:"type:int;not null;default:1;check:version > 0;comment:授权版本"`
	CreatedAt time.Time `gorm:"comment:创建时间"`
	UpdatedAt time.Time `gorm:"comment:更新时间"`
}
