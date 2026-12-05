package gormadapter

import "gorm.io/gorm"

// PostMigrate backfills occurred_at on legacy consumer dead-letter records
// using their created_at timestamp.
func PostMigrate(db *gorm.DB) error {
	return db.Model(&MessageConsumerDeadLetter{}).
		Where("occurred_at IS NULL").
		Update("occurred_at", gorm.Expr("created_at")).Error
}
