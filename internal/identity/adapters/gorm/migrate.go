package gormadapter

import (
	"fmt"

	"admin/internal/identity/domain"

	"gorm.io/gorm"
)

// PostMigrate backfills legacy non-default user avatars without validation
// status to legacy_unverified.
func PostMigrate(db *gorm.DB) error {
	if err := db.Unscoped().
		Model(&UserModel{}).
		Where("(avatar_validation_status IS NULL OR avatar_validation_status = ?) AND avatar IS NOT NULL AND avatar <> ? AND avatar NOT LIKE ?", "", "", "%/browser/image/normal.png").
		Update("avatar_validation_status", domain.AvatarValidationStatusLegacyUnverified).Error; err != nil {
		return fmt.Errorf("backfill user avatar validation status: %w", err)
	}
	return nil
}
