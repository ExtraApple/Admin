package gormadapter

import (
	"errors"
	"time"

	identitypassword "admin/internal/identity/adapters/password"
	"admin/internal/identity/domain"
	platformconfig "admin/internal/platform/config"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type seedRoleRecord struct{ gorm.Model }

type seedUserRoleBinding struct {
	ID             uint `gorm:"primaryKey"`
	UserID         uint
	RoleID         uint
	ScopeType      string
	OrganizationID uint
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (seedRoleRecord) TableName() string      { return "roles" }
func (seedUserRoleBinding) TableName() string { return "user_role_bindings" }

// SeedAdminUser provisions the configured Identity-owned administrator without
// exposing Authorization persistence models to the application composition root.
func SeedAdminUser(tx *gorm.DB, conf *platformconfig.Config) error {
	var adminRole seedRoleRecord
	if err := tx.Where("code = ? AND status = 1", "admin").First(&adminRole).Error; err != nil {
		return err
	}
	hasAdmin, err := hasActiveSuperAdmin(tx, adminRole.ID)
	if err != nil {
		return err
	}
	if hasAdmin {
		return nil
	}
	if conf.Admin.Username == "" {
		return errors.New("admin username is empty")
	}
	if conf.Admin.Password == "" {
		return errors.New("admin password is empty")
	}
	if conf.Admin.Email == "" {
		return errors.New("admin email is empty")
	}
	if !domain.ValidPassword(conf.Admin.Password, conf.Admin.Username) {
		return errors.New("admin password does not meet the security requirements")
	}

	var user UserModel
	result := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).Where("username = ? AND anonymized_at IS NULL", conf.Admin.Username).Order("id asc").Limit(1).Find(&user)
	if result.Error != nil {
		return result.Error
	}
	// Existing identities precede referenced roles in the lifecycle lock order.
	// Re-read the role under its shared lock before restoring or adding a link.
	var lockedRole seedRoleRecord
	if roleErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND code = ? AND status = 1", adminRole.ID, "admin").First(&lockedRole).Error; roleErr != nil {
		return roleErr
	}
	if result.RowsAffected > 0 {
		bound, err := hasUserRoleInTx(tx, user.ID, adminRole.ID)
		if err != nil {
			return err
		}
		if !bound {
			return errors.New("configured admin username already exists but is not bound to admin role")
		}
		return restoreSeedAdminUser(tx, user, conf.Admin.Password)
	}
	hashed, err := identitypassword.Bcrypt{}.Hash(conf.Admin.Password)
	if err != nil {
		return err
	}
	user = UserModel{Username: conf.Admin.Username, Password: hashed, Email: conf.Admin.Email, Nickname: conf.Admin.Nickname, Role: "user", Status: 1}
	if err := tx.Create(&user).Error; err != nil {
		return err
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&seedUserRoleBinding{
		UserID:         user.ID,
		RoleID:         adminRole.ID,
		ScopeType:      "global",
		OrganizationID: 0,
	}).Error
}

func restoreSeedAdminUser(tx *gorm.DB, user UserModel, password string) error {
	hashed, err := identitypassword.Bcrypt{}.Hash(password)
	if err != nil {
		return err
	}
	return tx.Unscoped().Model(&UserModel{}).Where("id = ? AND anonymized_at IS NULL", user.ID).Updates(map[string]any{"password": hashed, "status": 1, "deleted_at": nil}).Error
}

func hasActiveSuperAdmin(tx *gorm.DB, roleID uint) (bool, error) {
	var count int64
	if err := tx.Table("users").
		Joins("JOIN user_role_bindings ON user_role_bindings.user_id = users.id").
		Where("user_role_bindings.role_id = ? AND user_role_bindings.scope_type = ? AND user_role_bindings.organization_id = 0 AND users.status = ? AND users.deleted_at IS NULL", roleID, "global", 1).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func hasUserRoleInTx(tx *gorm.DB, userID, roleID uint) (bool, error) {
	var links []seedUserRoleBinding
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND role_id = ? AND scope_type = ? AND organization_id = 0", userID, roleID, "global").
		Limit(1).Find(&links).Error; err != nil {
		return false, err
	}
	return len(links) != 0, nil
}
