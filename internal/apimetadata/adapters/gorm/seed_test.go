package gormadapter_test

import (
	"context"
	"testing"

	gormadapter "admin/internal/apimetadata/adapters/gorm"
	"admin/testsupport/testutil"
)

func TestSyncCatalogAPIsInsertsPublicAndRestoresSoftDeletedWithoutOverwritingActive(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(gormadapter.Models()...); err != nil {
		t.Fatalf("migrate API models: %v", err)
	}

	specs := []gormadapter.CatalogAPISpec{
		{Name: "Ready", Method: "GET", Path: "/api/ready", Group: "system", NeedAuth: 0, NeedAudit: 1},
		{Name: "List Users", Method: "GET", Path: "/api/admin/users", Group: "user", PermissionCode: "admin.users.get", NeedAuth: 1, NeedAudit: 1},
	}
	if err := gormadapter.SyncCatalogAPIs(context.Background(), db, specs); err != nil {
		t.Fatalf("first SyncCatalogAPIs() error = %v", err)
	}

	var ready gormadapter.API
	if err := db.Where("method = ? AND path = ?", "GET", "/api/ready").First(&ready).Error; err != nil {
		t.Fatalf("load ready API: %v", err)
	}
	if ready.NeedAuth != 0 || ready.NeedAudit != 1 || ready.Status != 1 {
		t.Fatalf("public ready API = %+v", ready)
	}

	// Admin updates active API name and soft-deletes ready API.
	if err := db.Model(&gormadapter.API{}).Where("path = ?", "/api/admin/users").Update("name", "Custom Users").Error; err != nil {
		t.Fatalf("update active API: %v", err)
	}
	if err := db.Delete(&ready).Error; err != nil {
		t.Fatalf("soft-delete ready API: %v", err)
	}

	if err := gormadapter.SyncCatalogAPIs(context.Background(), db, specs); err != nil {
		t.Fatalf("second SyncCatalogAPIs() error = %v", err)
	}

	var restoredReady gormadapter.API
	if err := db.Where("method = ? AND path = ?", "GET", "/api/ready").First(&restoredReady).Error; err != nil {
		t.Fatalf("restored ready API not active: %v", err)
	}
	if restoredReady.Status != 1 {
		t.Fatalf("restored ready status = %d, want 1", restoredReady.Status)
	}

	var activeUsers gormadapter.API
	if err := db.Where("method = ? AND path = ?", "GET", "/api/admin/users").First(&activeUsers).Error; err != nil {
		t.Fatalf("load active users API: %v", err)
	}
	if activeUsers.Name != "Custom Users" {
		t.Fatalf("active admin config overwritten: %q", activeUsers.Name)
	}
}
