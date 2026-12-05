package app

import (
	apigorm "admin/internal/apimetadata/adapters/gorm"
	auditmodule "admin/internal/audit"
	authgorm "admin/internal/authorization/adapters/gorm"
	"admin/internal/dictionary"
	filesmodule "admin/internal/files"
	filesgorm "admin/internal/files/adapters/gorm"
	"admin/internal/identity"
	identitygorm "admin/internal/identity/adapters/gorm"
	messaginggorm "admin/internal/messaging/adapters/gorm"
	"admin/internal/navigation"
	"admin/internal/organization"
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

var migrationModels = func() []any {
	models := append([]any{}, identity.Models()...)
	models = append(models, authgorm.Models()...)
	models = append(models, navigation.Models()...)
	models = append(models, apigorm.Models()...)
	models = append(models, filesmodule.Models()...)
	models = append(models, auditmodule.Models()...)
	models = append(models, messaginggorm.Models()...)
	models = append(models, dictionary.Models()...)
	models = append(models, organization.Models()...)
	return models
}()

const minimumSupportedMySQLVersion = "8.0.16"

func validateMySQLServerVersion(version string) error {
	value := strings.ToLower(strings.TrimSpace(version))
	if value == "" || strings.Contains(value, "mariadb") {
		return fmt.Errorf("unsupported or unknown MySQL server version %q", version)
	}
	parts := strings.SplitN(strings.SplitN(value, "-", 2)[0], ".", 4)
	if len(parts) < 3 {
		return fmt.Errorf("unable to parse MySQL server version %q", version)
	}
	parsed := make([]int, 3)
	for index := range parsed {
		value, err := strconv.Atoi(parts[index])
		if err != nil {
			return fmt.Errorf("unable to parse MySQL server version %q: %w", version, err)
		}
		parsed[index] = value
	}
	if parsed[0] < 8 || (parsed[0] == 8 && (parsed[1] < 0 || (parsed[1] == 0 && parsed[2] < 16))) {
		return fmt.Errorf("MySQL server version %q is below minimum %s", version, minimumSupportedMySQLVersion)
	}
	return nil
}

func validateMySQLMigrationServer(db *gorm.DB) error {
	if db == nil || strings.ToLower(db.Dialector.Name()) != "mysql" {
		return nil
	}
	var version string
	if err := db.Raw("SELECT VERSION()").Scan(&version).Error; err != nil {
		return fmt.Errorf("read MySQL server version: %w", err)
	}
	return validateMySQLServerVersion(version)
}

func Migrate(db *gorm.DB) error {
	if err := validateMySQLMigrationServer(db); err != nil {
		return fmt.Errorf("validate MySQL migration server: %w", err)
	}
	if err := filesgorm.PreMigrate(db); err != nil {
		return fmt.Errorf("files pre-migrate: %w", err)
	}
	if err := db.AutoMigrate(migrationModels...); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	if err := filesgorm.PostMigrate(db); err != nil {
		return fmt.Errorf("files post-migrate: %w", err)
	}
	if err := identitygorm.PostMigrate(db); err != nil {
		return fmt.Errorf("identity post-migrate: %w", err)
	}
	if err := organization.PostMigrate(db); err != nil {
		return fmt.Errorf("organization post-migrate: %w", err)
	}
	if err := messaginggorm.PostMigrate(db); err != nil {
		return fmt.Errorf("messaging post-migrate: %w", err)
	}
	return nil
}
