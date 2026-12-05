package gormadapter

import (
	"fmt"

	"admin/internal/files"
	"admin/internal/uploadsecurity"

	"gorm.io/gorm"
)

// PreMigrate normalizes legacy NULL file purposes before AutoMigrate restores
// the NOT NULL constraint on files.purpose.
func PreMigrate(db *gorm.DB) error {
	if db.Migrator().HasTable(&files.File{}) && db.Migrator().HasColumn(&files.File{}, "purpose") {
		if err := db.Table("files").Where("purpose IS NULL").Update("purpose", string(uploadsecurity.PurposeManagedFile)).Error; err != nil {
			return fmt.Errorf("backfill legacy file purpose: %w", err)
		}
	}
	return nil
}

// PostMigrate backfills missing upload validation status and downgrades
// managed files validated outside the current V1 upload policy.
func PostMigrate(db *gorm.DB) error {
	if err := db.Unscoped().
		Model(&files.File{}).
		Where("validation_status IS NULL OR validation_status = ?", "").
		Update("validation_status", files.FileValidationStatusLegacyUnverified).Error; err != nil {
		return fmt.Errorf("backfill upload validation status: %w", err)
	}
	allowedMIMEs := uploadsecurity.ManagedFileAllowedMIMEs()
	if err := db.Unscoped().
		Model(&files.File{}).
		Where("purpose = ? OR purpose IS NULL OR purpose = ''", string(uploadsecurity.PurposeManagedFile)).
		Where(
			"validation_status = ? AND (content_type IS NULL OR content_type NOT IN ?)",
			files.FileValidationStatusValidated,
			allowedMIMEs,
		).
		Update("validation_status", files.FileValidationStatusLegacyUnverified).Error; err != nil {
		return fmt.Errorf("downgrade validated managed files outside V1 policy: %w", err)
	}
	return nil
}
