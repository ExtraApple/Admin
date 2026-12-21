package seeddata_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	apigorm "admin/internal/apimetadata/adapters/gorm"
	"admin/internal/apimetadata/application"
	"admin/internal/app"
	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/dictionary"
	"admin/internal/identity"
	"admin/internal/navigation"
	platformconfig "admin/internal/platform/config"
	"admin/internal/routecatalog"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRunInitializesRequiredData(t *testing.T) {
	db := setupSeedTestDB(t)
	conf := seedTestConfig()

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("run seed failed: %v", err)
	}

	assertCount(t, db.Model(&authgorm.Role{}).Where("code IN ?", []string{"admin", "user"}), 2, "default roles")
	assertCount(t, db.Model(&authgorm.PermissionGroup{}).Where("name IN ?", []string{"auth", "user", "role", "permission", "menu", "api", "organization", "dict", "file", "audit", "system"}), 11, "permission groups")
	assertCount(t, db.Model(&dictionary.Type{}).Where("code IN ?", []string{"user_status", "role_status", "menu_type", "api_method", "binding_scope", "role_scope_level"}), 6, "dict types")
	assertCount(t, db.Model(&dictionary.Type{}).Where("code = ?", "data_scope"), 0, "retired data_scope dict type")
	assertCount(t, db.Model(&apigorm.API{}).Where("method = ? AND path = ?", "GET", "/api/admin/users"), 1, "synced api")
	assertCount(t, db.Model(&authgorm.Permission{}).Where("code = ?", "admin.users.get"), 1, "synced api permission")
	assertCount(t, db.Model(&navigation.MenuModel{}).Where("path = ?", "/system/users"), 1, "default menu")
	assertCount(t, db.Model(&identity.User{}).Where("username = ?", conf.Admin.Username), 1, "seed admin")

	adminRole := findRoleByCode(t, db, "admin")
	userRole := findRoleByCode(t, db, "user")
	if adminRole.ScopeLevel != "global" || userRole.ScopeLevel != "scoped" {
		t.Fatalf("seeded role scope_levels: admin=%q user=%q; want global/scoped", adminRole.ScopeLevel, userRole.ScopeLevel)
	}
	adminUser := findUserByUsername(t, db, conf.Admin.Username)
	assertCount(t, db.Model(&authgorm.UserRoleBinding{}).Where("user_id = ? AND role_id = ? AND scope_type = ? AND organization_id = 0", adminUser.ID, adminRole.ID, "global"), 1, "admin global role binding")
	assertCount(t, db.Model(&authgorm.RolePermission{}).Where("role_id = ?", adminRole.ID), countRows(t, db.Model(&authgorm.Permission{})), "admin role permissions")
	assertCount(t, db.Model(&navigation.RoleMenuModel{}).Where("role_id = ?", adminRole.ID), countRows(t, db.Model(&navigation.MenuModel{})), "admin role menus")
}

func TestRunIsIdempotent(t *testing.T) {
	db := setupSeedTestDB(t)
	conf := seedTestConfig()

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("first seed run failed: %v", err)
	}
	before := seedTableCounts(t, db)

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("second seed run failed: %v", err)
	}
	after := seedTableCounts(t, db)

	if before != after {
		t.Fatalf("seed is not idempotent\nbefore: %+v\nafter:  %+v", before, after)
	}
}

func TestRunPreservesAdministratorWhenIdentityReadFails(t *testing.T) {
	for _, test := range []struct {
		name         string
		table        string
		disableAdmin bool
	}{
		{name: "enabled administrator lookup", table: "users"},
		{name: "configured user role binding lookup", table: "user_role_bindings", disableAdmin: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := setupSeedTestDB(t)
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := sqlDB.Close(); err != nil {
					t.Errorf("close seed test database: %v", err)
				}
			})
			conf := seedTestConfig()
			if err := runSeed(db, conf, seedTestRoutes()); err != nil {
				t.Fatalf("initial seed: %v", err)
			}
			before := findUserByUsername(t, db, conf.Admin.Username)
			if test.disableAdmin {
				if err := db.Model(&before).UpdateColumn("status", 0).Error; err != nil {
					t.Fatalf("disable configured administrator: %v", err)
				}
				before.Status = 0
			}
			if err := db.Create(&authgorm.UserAccessVersion{UserID: before.ID, Version: 7}).Error; err != nil {
				t.Fatalf("create version sentinel: %v", err)
			}
			adminRole := findRoleByCode(t, db, "admin")
			var menu navigation.MenuModel
			if err := db.Where("path = ?", "/system/users").First(&menu).Error; err != nil {
				t.Fatalf("find menu: %v", err)
			}
			if err := db.Delete(&menu).Error; err != nil {
				t.Fatalf("prepare menu requiring Finalize restoration: %v", err)
			}

			// Fail one database read only; subsequent reads remain available.
			readFailure := errors.New("administrator lookup unavailable")
			failed := false
			const callback = "test:seed-identity-read-failure"
			queries := db.Callback().Query()
			if err := queries.Before("gorm:query").Register(callback, func(query *gorm.DB) {
				if !failed && query.Statement.Table == test.table {
					failed = true
					query.AddError(readFailure)
				}
			}); err != nil {
				t.Fatalf("register read failure: %v", err)
			}
			t.Cleanup(func() {
				if err := queries.Remove(callback); err != nil {
					t.Errorf("remove read failure: %v", err)
				}
			})
			conf.Admin.Password = "ReplacementSeed@123456"
			routes := append(seedTestRoutes(), seedTestRoute{Method: "GET", Path: "/api/admin/seed-checkpoint"})
			if err := runSeed(db, conf, routes); !errors.Is(err, readFailure) {
				t.Fatalf("seed error = %v, want the database read failure", err)
			}

			after := findUserByUsername(t, db, conf.Admin.Username)
			if after.ID != before.ID || after.Password != before.Password || after.Status != before.Status || after.DeletedAt.Valid != before.DeletedAt.Valid {
				t.Fatal("failed identity read changed the configured administrator")
			}
			assertCount(t, db.Model(&authgorm.UserRoleBinding{}).Where("user_id = ? AND role_id = ? AND scope_type = ? AND organization_id = 0", before.ID, adminRole.ID, "global"), 1, "retained administrator binding")
			assertCount(t, db.Model(&identity.User{}).Where("username = ?", conf.Admin.Username), 1, "unchanged administrator identity")
			var version authgorm.UserAccessVersion
			if err := db.First(&version, "user_id = ?", before.ID).Error; err != nil {
				t.Fatalf("read version sentinel: %v", err)
			}
			if version.Version != 7 {
				t.Fatalf("version after failed seed = %d, want unchanged 7", version.Version)
			}
			assertCount(t, db.Model(&navigation.MenuModel{}).Where("path = ?", "/system/users"), 0, "rolled back Finalize menu restoration")
			assertCount(t, db.Model(&apigorm.API{}).Where("path = ?", "/api/admin/seed-checkpoint"), 1, "retained earlier API synchronization")
			assertCount(t, db.Model(&authgorm.Permission{}).Where("code = ?", "admin.seed-checkpoint.get"), 1, "retained earlier permission synchronization")
		})
	}
}

func TestRunRejectsConfiguredUsernameWithoutAdministratorBinding(t *testing.T) {
	db := setupSeedTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close seed test database: %v", err)
		}
	})
	conf := seedTestConfig()
	user := identity.User{
		Username: conf.Admin.Username,
		Password: "unchanged ordinary-user password",
		Email:    conf.Admin.Email,
		Role:     "admin", // The legacy field is not an administrator binding.
		Status:   1,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create configured ordinary user: %v", err)
	}
	if err := db.Create(&authgorm.UserAccessVersion{UserID: user.ID, Version: 7}).Error; err != nil {
		t.Fatalf("create version sentinel: %v", err)
	}
	if err := runSeed(db, conf, seedTestRoutes()); err == nil {
		t.Fatal("seed accepted a configured user without an administrator binding")
	}
	after := findUserByUsername(t, db, conf.Admin.Username)
	if after.ID != user.ID || after.Password != user.Password || after.Status != user.Status {
		t.Fatal("seed changed the configured ordinary user's identity or credentials")
	}
	assertCount(t, db.Model(&authgorm.UserRoleBinding{}).Where("user_id = ?", user.ID), 0, "ordinary user not promoted")
	var version authgorm.UserAccessVersion
	if err := db.First(&version, "user_id = ?", user.ID).Error; err != nil {
		t.Fatalf("read version sentinel: %v", err)
	}
	if version.Version != 7 {
		t.Fatalf("ordinary user version = %d, want unchanged 7", version.Version)
	}
}

func TestRunDoesNotMaintainUserAccessVersions(t *testing.T) {
	db := setupSeedTestDB(t)
	conf := seedTestConfig()

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("initial seed run failed: %v", err)
	}
	adminUser := findUserByUsername(t, db, conf.Admin.Username)
	assertCount(
		t,
		db.Model(&authgorm.UserAccessVersion{}).
			Where("user_id = ?", adminUser.ID),
		0,
		"seed admin access versions",
	)

	if err := db.Model(&adminUser).Update("status", 0).Error; err != nil {
		t.Fatalf("prepare disabled seed admin: %v", err)
	}
	if err := db.Create(&authgorm.UserAccessVersion{
		UserID:  adminUser.ID,
		Version: 7,
	}).Error; err != nil {
		t.Fatalf("create seed admin access version sentinel: %v", err)
	}
	if err := db.Delete(&adminUser).Error; err != nil {
		t.Fatalf("soft delete seed admin: %v", err)
	}

	unrelatedUser := identity.User{
		Username: "seed-unrelated-user",
		Password: "not-used",
		Email:    "seed-unrelated-user@test.local",
		Status:   1,
	}
	if err := db.Create(&unrelatedUser).Error; err != nil {
		t.Fatalf("create unrelated user: %v", err)
	}
	if err := db.Create(&authgorm.UserAccessVersion{
		UserID:  unrelatedUser.ID,
		Version: 13,
	}).Error; err != nil {
		t.Fatalf("create unrelated access version sentinel: %v", err)
	}

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("seed restore run failed: %v", err)
	}

	var restoredAdmin identity.User
	if err := db.First(&restoredAdmin, adminUser.ID).Error; err != nil {
		t.Fatalf("reload restored seed admin: %v", err)
	}
	if restoredAdmin.Status != 1 || restoredAdmin.DeletedAt.Valid {
		t.Fatalf(
			"restored seed admin status/deleted = %d/%v, want 1/false",
			restoredAdmin.Status,
			restoredAdmin.DeletedAt.Valid,
		)
	}
	var adminAccessVersion authgorm.UserAccessVersion
	if err := db.First(
		&adminAccessVersion,
		"user_id = ?",
		adminUser.ID,
	).Error; err != nil {
		t.Fatalf("reload seed admin access version sentinel: %v", err)
	}
	if adminAccessVersion.Version != 7 {
		t.Fatalf(
			"seed changed admin access version = %d, want unchanged 7",
			adminAccessVersion.Version,
		)
	}

	var unrelatedAccessVersion authgorm.UserAccessVersion
	if err := db.First(
		&unrelatedAccessVersion,
		"user_id = ?",
		unrelatedUser.ID,
	).Error; err != nil {
		t.Fatalf("reload unrelated access version sentinel: %v", err)
	}
	if unrelatedAccessVersion.Version != 13 {
		t.Fatalf(
			"seed repaired unrelated access version = %d, want unchanged 13",
			unrelatedAccessVersion.Version,
		)
	}
}

func TestRunRestoresMissingAndSoftDeletedData(t *testing.T) {
	db := setupSeedTestDB(t)
	conf := seedTestConfig()

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("first seed run failed: %v", err)
	}

	adminRole := findRoleByCode(t, db, "admin")
	var permission authgorm.Permission
	if err := db.Where("code = ?", "admin.users.get").First(&permission).Error; err != nil {
		t.Fatalf("find permission failed: %v", err)
	}
	var menu navigation.MenuModel
	if err := db.Where("path = ?", "/system/users").First(&menu).Error; err != nil {
		t.Fatalf("find menu failed: %v", err)
	}

	if err := db.Where("role_id = ? AND permission_id = ?", adminRole.ID, permission.ID).Delete(&authgorm.RolePermission{}).Error; err != nil {
		t.Fatalf("delete role permission failed: %v", err)
	}
	if err := db.Delete(&menu).Error; err != nil {
		t.Fatalf("soft delete menu failed: %v", err)
	}

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("second seed run failed: %v", err)
	}

	assertCount(t, db.Model(&authgorm.RolePermission{}).Where("role_id = ? AND permission_id = ?", adminRole.ID, permission.ID), 1, "restored admin role permission")
	assertCount(t, db.Model(&navigation.MenuModel{}).Where("path = ?", "/system/users"), 1, "restored soft-deleted menu")
}

func TestRunDoesNotOverwriteEditableMenuFields(t *testing.T) {
	db := setupSeedTestDB(t)
	conf := seedTestConfig()

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("first seed run failed: %v", err)
	}

	var menu navigation.MenuModel
	if err := db.Where("path = ?", "/system/users").First(&menu).Error; err != nil {
		t.Fatalf("find menu failed: %v", err)
	}
	if err := db.Model(&menu).Updates(map[string]any{
		"name": "Account Center",
		"sort": 99,
	}).Error; err != nil {
		t.Fatalf("update menu failed: %v", err)
	}

	if err := runSeed(db, conf, seedTestRoutes()); err != nil {
		t.Fatalf("second seed run failed: %v", err)
	}

	var updated navigation.MenuModel
	if err := db.Where("path = ?", "/system/users").First(&updated).Error; err != nil {
		t.Fatalf("find updated menu failed: %v", err)
	}
	if updated.Name != "Account Center" || updated.Sort != 99 {
		t.Fatalf("seed overwrote editable menu fields, got name=%q sort=%d", updated.Name, updated.Sort)
	}
}

func setupSeedTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&identity.User{},
		&authgorm.UserAccessVersion{},
		&authgorm.Role{},
		&authgorm.UserRoleBinding{},
		&authgorm.PermissionGroup{},
		&authgorm.Permission{},
		&authgorm.RolePermission{},
		&navigation.MenuModel{},
		&navigation.RoleMenuModel{},
		&navigation.MenuAPIModel{},
		&dictionary.Type{},
		&dictionary.Item{},
		&apigorm.API{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}

	return db
}

func seedTestConfig() platformconfig.Config {
	var conf platformconfig.Config
	conf.Admin.Username = "seed_admin"
	conf.Admin.Password = "SeedAdmin@123456"
	conf.Admin.Email = "seed_admin@test.local"
	conf.Admin.Nickname = "Seed Admin"
	return conf
}

type seedTestRoute struct{ Method, Path string }

func seedTestRoutes() []seedTestRoute {
	return []seedTestRoute{
		{Method: "GET", Path: "/api/admin/users"},
		{Method: "POST", Path: "/api/admin/apis/:id/menu-button"},
		{Method: "POST", Path: "/api/login"},
		{Method: "GET", Path: "/ping"},
	}
}

func runSeed(db *gorm.DB, conf platformconfig.Config, routes []seedTestRoute) error {
	descriptors := make([]routecatalog.Descriptor, len(routes))
	for index, route := range routes {
		access := routecatalog.PermissionControlled
		if route.Path == "/api/login" || route.Path == "/ping" {
			access = routecatalog.Public
		}
		permissionCode := ""
		if access == routecatalog.PermissionControlled {
			permissionCode = application.DerivePermissionCode(route.Method, route.Path)
		}
		descriptors[index] = routecatalog.Descriptor{
			Method: route.Method, Path: route.Path, Access: access,
			Handler: func(*gin.Context) {}, Name: route.Method + " " + route.Path,
			Group: "test", DefaultPermissionCode: permissionCode, DefaultAuditCategory: "test",
			OpenAPI: routecatalog.Operation{Summary: route.Method + " " + route.Path, Request: routecatalog.RequestBody{Kind: routecatalog.NoBody}, Responses: map[int]routecatalog.Response{http.StatusOK: {Description: "ok", Kind: routecatalog.JSONBody, Schema: reflect.TypeOf(map[string]any{})}}},
		}
	}
	catalog, err := routecatalog.New(descriptors)
	if err != nil {
		return err
	}
	return app.SeedCatalog(context.Background(), conf, db, zap.NewNop(), catalog)
}

type seedCounts struct {
	Roles            int64
	PermissionGroups int64
	DictTypes        int64
	DictItems        int64
	APIs             int64
	Permissions      int64
	Menus            int64
	RolePermissions  int64
	RoleMenus        int64
	Users            int64
	UserRoleBindings int64
}

func seedTableCounts(t *testing.T, db *gorm.DB) seedCounts {
	t.Helper()
	return seedCounts{
		Roles:            countRows(t, db.Model(&authgorm.Role{})),
		PermissionGroups: countRows(t, db.Model(&authgorm.PermissionGroup{})),
		DictTypes:        countRows(t, db.Model(&dictionary.Type{})),
		DictItems:        countRows(t, db.Model(&dictionary.Item{})),
		APIs:             countRows(t, db.Model(&apigorm.API{})),
		Permissions:      countRows(t, db.Model(&authgorm.Permission{})),
		Menus:            countRows(t, db.Model(&navigation.MenuModel{})),
		RolePermissions:  countRows(t, db.Model(&authgorm.RolePermission{})),
		RoleMenus:        countRows(t, db.Model(&navigation.RoleMenuModel{})),
		Users:            countRows(t, db.Model(&identity.User{})),
		UserRoleBindings: countRows(t, db.Model(&authgorm.UserRoleBinding{})),
	}
}

func assertCount(t *testing.T, query *gorm.DB, want int64, name string) {
	t.Helper()
	if got := countRows(t, query); got != want {
		t.Fatalf("%s count mismatch: got %d, want %d", name, got, want)
	}
}

func countRows(t *testing.T, query *gorm.DB) int64 {
	t.Helper()
	var count int64
	if err := query.Count(&count).Error; err != nil {
		t.Fatalf("count rows failed: %v", err)
	}
	return count
}

func findRoleByCode(t *testing.T, db *gorm.DB, code string) authgorm.Role {
	t.Helper()
	var role authgorm.Role
	if err := db.Where("code = ?", code).First(&role).Error; err != nil {
		t.Fatalf("find role %q failed: %v", code, err)
	}
	return role
}

func findUserByUsername(t *testing.T, db *gorm.DB, username string) identity.User {
	t.Helper()
	var user identity.User
	if err := db.Where("username = ?", username).First(&user).Error; err != nil {
		t.Fatalf("find user %q failed: %v", username, err)
	}
	return user
}
