package app_test

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	apigorm "admin/internal/apimetadata/adapters/gorm"
	"admin/internal/app"
	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/dictionary"
	"admin/internal/identity"
	"admin/internal/navigation"
	platformconfig "admin/internal/platform/config"
	"admin/internal/routecatalog"
	"admin/testsupport/testutil"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestSeedCatalogUsesValidatedSnapshotAndRemainsIdempotent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testutil.OpenIsolatedSQLite(t)
	if err := app.Migrate(db); err != nil {
		t.Fatalf("migrate seed database: %v", err)
	}
	catalog, err := routecatalog.New([]routecatalog.Descriptor{{
		Method: http.MethodGet, Path: "/api/admin/users", Access: routecatalog.PermissionControlled,
		Handler: func(*gin.Context) {}, Name: "List Users", Group: "user",
		DefaultPermissionCode: "admin.users.get", DefaultAuditCategory: "user",
		OpenAPI: routecatalog.Operation{
			Summary: "List Users", Request: routecatalog.RequestBody{Kind: routecatalog.NoBody},
			Responses: map[int]routecatalog.Response{
				http.StatusOK: {Description: "success", Kind: routecatalog.JSONBody, Schema: reflect.TypeOf(map[string]any{})},
			},
		},
	}})
	if err != nil {
		t.Fatalf("build Route Catalog: %v", err)
	}
	conf := platformconfig.Config{}
	conf.Admin.Username = "seed_admin"
	conf.Admin.Password = "SeedAdmin@123456"
	conf.Admin.Email = "seed_admin@test.local"
	conf.Admin.Nickname = "Seed Admin"

	for run := 1; run <= 2; run++ {
		if err := app.SeedCatalog(context.Background(), conf, db, zap.NewNop(), catalog); err != nil {
			t.Fatalf("Seed Catalog run %d: %v", run, err)
		}
	}
	assertSeedCount(t, db.Model(&apigorm.API{}).Where("method = ? AND path = ?", http.MethodGet, "/api/admin/users"), 1, "Catalog API")
	assertSeedCount(t, db.Model(&authgorm.Permission{}).Where("code = ?", "admin.users.get"), 1, "Catalog permission")
	assertSeedCount(t, db.Model(&identity.User{}).Where("username = ?", conf.Admin.Username), 1, "admin user")
}

func assertSeedCount(t *testing.T, query *gorm.DB, want int64, label string) {
	t.Helper()
	var count int64
	if err := query.Count(&count).Error; err != nil {
		t.Fatalf("count %s: %v", label, err)
	}
	if count != want {
		t.Fatalf("%s count = %d, want %d", label, count, want)
	}
}

func TestSeedCatalogDoesNotCreatePermissionForUndeclaredAPI(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := app.Migrate(db); err != nil {
		t.Fatalf("migrate seed database: %v", err)
	}
	ghost := apigorm.API{
		Name: "Ghost API", Method: http.MethodGet, Path: "/api/ghost",
		Status: 1, NeedAuth: 1, PermissionCode: "ghost.read",
	}
	if err := db.Create(&ghost).Error; err != nil {
		t.Fatalf("create undeclared API metadata: %v", err)
	}
	catalog, err := routecatalog.New([]routecatalog.Descriptor{{
		Method: http.MethodGet, Path: "/ping", Access: routecatalog.Public,
		Handler: func(*gin.Context) {}, Name: "Ping", Group: "system",
		DefaultAuditCategory: "system",
		OpenAPI: routecatalog.Operation{
			Summary: "Ping", Request: routecatalog.RequestBody{Kind: routecatalog.NoBody},
			Responses: map[int]routecatalog.Response{http.StatusNoContent: {Description: "ok", Kind: routecatalog.NoBody}},
		},
	}})
	if err != nil {
		t.Fatalf("build Route Catalog: %v", err)
	}
	conf := platformconfig.Config{}
	conf.Admin.Username = "seed_admin"
	conf.Admin.Password = "SeedAdmin@123456"
	conf.Admin.Email = "seed_admin@test.local"
	if err := app.SeedCatalog(context.Background(), conf, db, zap.NewNop(), catalog); err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
	assertSeedCount(t, db.Model(&authgorm.Permission{}).Where("code = ?", "ghost.read"), 0, "undeclared API permission")
}

func TestSeedCatalogPreservesDescriptorMetadataForNewAPI(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := app.Migrate(db); err != nil {
		t.Fatalf("migrate seed database: %v", err)
	}
	catalog, err := routecatalog.New([]routecatalog.Descriptor{{
		Method: http.MethodPost, Path: "/api/admin/catalog-metadata", Access: routecatalog.PermissionControlled,
		Handler: func(*gin.Context) {}, Name: "Catalog Metadata", Group: "catalog",
		DefaultPermissionCode: "catalog.metadata.post", DefaultAuditCategory: "permission",
		OpenAPI: routecatalog.Operation{
			Summary: "Catalog Metadata", Request: routecatalog.RequestBody{Kind: routecatalog.NoBody},
			Responses: map[int]routecatalog.Response{http.StatusNoContent: {Description: "ok", Kind: routecatalog.NoBody}},
		},
	}})
	if err != nil {
		t.Fatalf("build Route Catalog: %v", err)
	}
	conf := platformconfig.Config{}
	conf.Admin.Username = "seed_admin"
	conf.Admin.Password = "SeedAdmin@123456"
	conf.Admin.Email = "seed_admin@test.local"
	if err := app.SeedCatalog(context.Background(), conf, db, zap.NewNop(), catalog); err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
	var metadata apigorm.API
	if err := db.Where("method = ? AND path = ?", http.MethodPost, "/api/admin/catalog-metadata").First(&metadata).Error; err != nil {
		t.Fatalf("read seeded API metadata: %v", err)
	}
	if metadata.Name != "Catalog Metadata" || metadata.Group != "catalog" || metadata.PermissionCode != "catalog.metadata.post" {
		t.Fatalf("seeded metadata = name %q group %q permission %q", metadata.Name, metadata.Group, metadata.PermissionCode)
	}
}

func TestSeedCatalogDoesNotTriggerRecordNotFoundQueries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rawDB := testutil.OpenIsolatedSQLite(t)
	if err := app.Migrate(rawDB); err != nil {
		t.Fatalf("migrate seed database: %v", err)
	}

	var gormLogs bytes.Buffer
	strictLogger := gormlogger.New(
		log.New(&gormLogs, "\r\n", log.LstdFlags),
		gormlogger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  gormlogger.Warn,
			IgnoreRecordNotFoundError: false,
			Colorful:                  false,
		},
	)
	db := rawDB.Session(&gorm.Session{Logger: strictLogger})

	newDescriptor := func(method, path, name, permissionCode string, access routecatalog.AccessLevel) routecatalog.Descriptor {
		return routecatalog.Descriptor{
			Method: method, Path: path, Access: access,
			Handler: func(*gin.Context) {}, Name: name, Group: "user",
			DefaultPermissionCode: permissionCode, DefaultAuditCategory: "user",
			OpenAPI: routecatalog.Operation{
				Summary: name, Request: routecatalog.RequestBody{Kind: routecatalog.NoBody},
				Responses: map[int]routecatalog.Response{
					http.StatusOK: {Description: "ok", Kind: routecatalog.JSONBody, Schema: reflect.TypeOf(map[string]any{})},
				},
			},
		}
	}

	catalog, err := routecatalog.New([]routecatalog.Descriptor{
		newDescriptor(http.MethodGet, "/api/admin/deleted-users", "List Deleted Users", "admin.deleted-users.get", routecatalog.PermissionControlled),
		newDescriptor(http.MethodPost, "/api/admin/users/:id/restore", "Restore User", "admin.users.id.restore.post", routecatalog.PermissionControlled),
		newDescriptor(http.MethodPost, "/api/admin/users/:id/anonymize", "Anonymize User", "admin.users.id.anonymize.post", routecatalog.PermissionControlled),
		newDescriptor(http.MethodGet, "/ping", "Ping", "", routecatalog.Public),
	})
	if err != nil {
		t.Fatalf("build Route Catalog: %v", err)
	}
	conf := platformconfig.Config{}
	conf.Admin.Username = "seed_clean_admin"
	conf.Admin.Password = "SeedAdmin@123456"
	conf.Admin.Email = "seed_clean_admin@test.local"
	conf.Admin.Nickname = "Seed Clean Admin"

	if err := app.SeedCatalog(context.Background(), conf, db, zap.NewNop(), catalog); err != nil {
		t.Fatalf("initial SeedCatalog failed: %v", err)
	}
	if strings.Contains(gormLogs.String(), "record not found") {
		t.Fatalf("initial SeedCatalog emitted unexpected record not found logs:\n%s", gormLogs.String())
	}

	// Soft-delete one record from each seeded entity type and verify SeedCatalog restores all of them cleanly.
	if err := rawDB.Where("path = ?", "/api/admin/users/:id/restore").Delete(&apigorm.API{}).Error; err != nil {
		t.Fatalf("soft-delete API: %v", err)
	}
	if err := rawDB.Where("name = ?", "user").Delete(&authgorm.PermissionGroup{}).Error; err != nil {
		t.Fatalf("soft-delete permission group: %v", err)
	}
	if err := rawDB.Where("code = ?", "user_status").Delete(&dictionary.Type{}).Error; err != nil {
		t.Fatalf("soft-delete dict type: %v", err)
	}
	if err := rawDB.Where("type_code = ? AND value = ?", "user_status", "1").Delete(&dictionary.Item{}).Error; err != nil {
		t.Fatalf("soft-delete dict item: %v", err)
	}
	if err := rawDB.Where("path = ?", "/system/users").Delete(&navigation.MenuModel{}).Error; err != nil {
		t.Fatalf("soft-delete menu: %v", err)
	}
	if err := rawDB.Where("username = ?", conf.Admin.Username).Delete(&identity.User{}).Error; err != nil {
		t.Fatalf("soft-delete admin user: %v", err)
	}

	gormLogs.Reset()
	if err := app.SeedCatalog(context.Background(), conf, db, zap.NewNop(), catalog); err != nil {
		t.Fatalf("restoration SeedCatalog failed: %v", err)
	}
	if strings.Contains(gormLogs.String(), "record not found") {
		t.Fatalf("restoration SeedCatalog emitted unexpected record not found logs:\n%s", gormLogs.String())
	}

	assertSeedCount(t, rawDB.Model(&apigorm.API{}).Where("path = ?", "/api/admin/users/:id/restore"), 1, "restored API")
	assertSeedCount(t, rawDB.Model(&authgorm.PermissionGroup{}).Where("name = ?", "user"), 1, "restored permission group")
	assertSeedCount(t, rawDB.Model(&dictionary.Type{}).Where("code = ?", "user_status"), 1, "restored dict type")
	assertSeedCount(t, rawDB.Model(&dictionary.Item{}).Where("type_code = ? AND value = ?", "user_status", "1"), 1, "restored dict item")
	assertSeedCount(t, rawDB.Model(&navigation.MenuModel{}).Where("path = ?", "/system/users"), 1, "restored menu")
	assertSeedCount(t, rawDB.Model(&identity.User{}).Where("username = ?", conf.Admin.Username), 1, "restored admin user")
}
