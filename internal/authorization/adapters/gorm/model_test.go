package gormadapter_test

import (
	"testing"

	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/testsupport/testutil"
)

func TestModelsMigrateAuthorizationOwnedRBACTables(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(authgorm.Models()...); err != nil {
		t.Fatalf("migrate authorization models: %v", err)
	}
	for _, table := range []string{
		"roles", "user_role_bindings", "permissions", "role_permissions", "permission_groups", "user_access_versions",
	} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("authorization migration should own table %q", table)
		}
	}
	for _, retired := range []string{"user_roles", "role_data_scopes"} {
		if db.Migrator().HasTable(retired) {
			t.Fatalf("authorization migration must not declare retired table %q", retired)
		}
	}
	if !db.Migrator().HasColumn(&authgorm.Role{}, "scope_level") {
		t.Fatal("roles table missing scope_level column")
	}
	if db.Migrator().HasColumn(&authgorm.Role{}, "data_scope") {
		t.Fatal("roles table must not declare retired data_scope column")
	}

	// Verify DB check constraints reject invalid role scope_level and (scope_type, organization_id) pairs.
	if err := db.Create(&authgorm.Role{Name: "Bad", Code: "bad", Status: 1, ScopeLevel: "invalid"}).Error; err == nil {
		t.Fatal("expected check constraint error for invalid roles.scope_level")
	}
	for _, invalid := range []authgorm.UserRoleBinding{
		{UserID: 1, RoleID: 1, ScopeType: "global", OrganizationID: 5},
		{UserID: 1, RoleID: 1, ScopeType: "self", OrganizationID: 5},
		{UserID: 1, RoleID: 1, ScopeType: "org", OrganizationID: 0},
		{UserID: 1, RoleID: 1, ScopeType: "org_tree", OrganizationID: 0},
		{UserID: 1, RoleID: 1, ScopeType: "custom", OrganizationID: 1},
	} {
		if err := db.Create(&invalid).Error; err == nil {
			t.Fatalf("expected check constraint error for invalid binding %+v", invalid)
		}
	}
}
