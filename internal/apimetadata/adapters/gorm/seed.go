package gormadapter

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
)

// CatalogAPISpec describes one normalized Route Catalog entry for startup API
// synchronization.
type CatalogAPISpec struct {
	Name           string
	Method         string
	Path           string
	Group          string
	PermissionCode string
	NeedAuth       int
	NeedAudit      int
}

// SyncCatalogAPIs restores soft-deleted catalog APIs and inserts newly declared
// routes without overwriting active administrator-managed API configurations.
func SyncCatalogAPIs(ctx context.Context, db *gorm.DB, specs []CatalogAPISpec) error {
	for _, spec := range specs {
		var existing API
		result := db.WithContext(ctx).Unscoped().Where("method = ? AND path = ?", spec.Method, spec.Path).Order("id asc").Limit(1).Find(&existing)
		if result.Error != nil {
			return errors.New("查询API失败: " + result.Error.Error())
		}
		if result.RowsAffected > 0 {
			updates := map[string]any{}
			if existing.DeletedAt.Valid {
				updates["deleted_at"] = nil
				updates["status"] = 1
			}
			if len(updates) > 0 {
				if err := db.WithContext(ctx).Unscoped().Model(&existing).Updates(updates).Error; err != nil {
					return errors.New("同步API配置失败: " + err.Error())
				}
			}
			continue
		}
		api := API{
			Name:           strings.TrimSpace(spec.Name),
			Method:         spec.Method,
			Path:           spec.Path,
			Group:          strings.TrimSpace(spec.Group),
			PermissionCode: strings.TrimSpace(spec.PermissionCode),
			Status:         1,
			NeedAuth:       spec.NeedAuth,
			NeedAudit:      spec.NeedAudit,
		}
		if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&api).Error; err != nil {
				return err
			}
			if spec.NeedAuth == 0 {
				if err := tx.Model(&api).UpdateColumn("need_auth", 0).Error; err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return errors.New("同步API失败: " + err.Error())
		}
	}
	return nil
}
