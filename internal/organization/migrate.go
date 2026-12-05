package organization

import (
	"time"

	"gorm.io/gorm"
)

// PostMigrate backfills created_at for legacy membership rows created before
// membership join timestamps were tracked.
func PostMigrate(db *gorm.DB) error {
	return db.Model(&Membership{}).
		Where("created_at IS NULL").
		Update("created_at", time.Now().UTC()).Error
}
