package gormadapter_test

import (
	"testing"

	"admin/internal/files"
	gormadapter "admin/internal/files/adapters/gorm"
	"admin/testsupport/testutil"
)

func TestFilesPreAndPostMigrateNormalizePurposeAndDowngradeOutsideV1Policy(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.Exec("CREATE TABLE files (id integer primary key, created_at datetime, updated_at datetime, deleted_at datetime, name text, bucket text not null, object_name text not null, content_type text, detected_content_type text, content_sha256 text, size integer, uploader_id integer, purpose text, logical_message_id text, binding_expires_at datetime, validation_status text, validation_policy_version text, validation_error_code text, validated_at datetime)").Error; err != nil {
		t.Fatalf("create legacy files table: %v", err)
	}
	if err := db.Exec("INSERT INTO files (id, bucket, object_name, content_type, purpose, validation_status) VALUES (1, 'files', 'legacy-null.pdf', 'application/pdf', NULL, ''), (2, 'files', 'managed-img.png', 'image/png', 'managed_file', 'validated'), (3, 'files', 'managed-pdf.pdf', 'application/pdf', 'managed_file', 'validated'), (4, 'files', 'msg-img.png', 'image/png', 'message_image', 'validated')").Error; err != nil {
		t.Fatalf("insert legacy file rows: %v", err)
	}

	if err := gormadapter.PreMigrate(db); err != nil {
		t.Fatalf("PreMigrate() error = %v", err)
	}
	if err := db.AutoMigrate(files.Models()...); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}
	if err := gormadapter.PostMigrate(db); err != nil {
		t.Fatalf("PostMigrate() error = %v", err)
	}
	// Idempotent second run must not alter results.
	if err := gormadapter.PostMigrate(db); err != nil {
		t.Fatalf("second PostMigrate() error = %v", err)
	}

	var rows []files.File
	if err := db.Order("id asc").Find(&rows).Error; err != nil {
		t.Fatalf("query migrated files: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	if rows[0].Purpose != "managed_file" || rows[0].ValidationStatus != files.FileValidationStatusLegacyUnverified {
		t.Fatalf("row 1 legacy NULL purpose/status = %+v", rows[0])
	}
	if rows[1].ValidationStatus != files.FileValidationStatusLegacyUnverified {
		t.Fatalf("row 2 managed image should downgrade: %+v", rows[1])
	}
	if rows[2].ValidationStatus != files.FileValidationStatusValidated {
		t.Fatalf("row 3 managed pdf should remain validated: %+v", rows[2])
	}
	if rows[3].ValidationStatus != files.FileValidationStatusValidated {
		t.Fatalf("row 4 message image should remain validated: %+v", rows[3])
	}
}
