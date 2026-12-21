package gormadapter_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	authgorm "admin/internal/authorization/adapters/gorm"
	identitygorm "admin/internal/identity/adapters/gorm"
	identitypassword "admin/internal/identity/adapters/password"
	platformconfig "admin/internal/platform/config"
	"admin/testsupport/testutil"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func seedLifecycleFixture(t *testing.T) (*gorm.DB, *platformconfig.Config, identitygorm.UserModel, authgorm.Role) {
	t.Helper()
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(&identitygorm.UserModel{}, &authgorm.Role{}, &authgorm.UserRoleBinding{}, &authgorm.UserAccessVersion{}); err != nil {
		t.Fatal(err)
	}
	conf := &platformconfig.Config{}
	conf.Admin.Username = "seed-lifecycle"
	conf.Admin.Password = "ReplacementPass123!"
	conf.Admin.Email = "seed-lifecycle@example.com"
	role := authgorm.Role{Name: "Administrator", Code: "admin", Status: 1}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	user := identitygorm.UserModel{Username: conf.Admin.Username, Email: conf.Admin.Email, Password: "original-password-hash", Status: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&authgorm.UserRoleBinding{UserID: user.ID, RoleID: role.ID, ScopeType: "global", OrganizationID: 0}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&authgorm.UserAccessVersion{UserID: user.ID, Version: 7}).Error; err != nil {
		t.Fatal(err)
	}
	return db, conf, user, role
}

func TestSeedAdminRestorationRollsBackWithOwningTransaction(t *testing.T) {
	db, conf, user, _ := seedLifecycleFixture(t)
	if err := db.Model(&user).UpdateColumn("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&user).Error; err != nil {
		t.Fatal(err)
	}
	failure := errors.New("later seed owner failed")
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := identitygorm.SeedAdminUser(tx, conf); err != nil {
			return err
		}
		var restored identitygorm.UserModel
		if err := tx.First(&restored, user.ID).Error; err != nil {
			return err
		}
		if restored.Status != 1 || restored.DeletedAt.Valid {
			t.Fatalf("user not restored inside owning transaction: %#v", restored)
		}
		return failure
	}); !errors.Is(err, failure) {
		t.Fatalf("seed transaction error = %v", err)
	}
	var after identitygorm.UserModel
	if err := db.Unscoped().First(&after, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.Status != 0 || !after.DeletedAt.Valid || after.Password != user.Password {
		t.Fatalf("seed restoration escaped rollback: %#v", after)
	}
	version, err := authgorm.NewAccessVersions(db).Current(context.Background(), user.ID)
	if err != nil || version != 7 {
		t.Fatalf("retained authorization version = %d, %v", version, err)
	}
}

func TestSeedAdminDoesNotRecreateClearedBindingOrRewritePassword(t *testing.T) {
	db, conf, user, role := seedLifecycleFixture(t)
	if err := db.Model(&user).UpdateColumn("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&authgorm.UserRoleBinding{}, "user_id = ? AND role_id = ?", user.ID, role.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return identitygorm.SeedAdminUser(tx, conf) }); err == nil {
		t.Fatal("seed accepted a retained user whose administrator binding was cleared")
	}
	var after identitygorm.UserModel
	if err := db.Unscoped().First(&after, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.Status != 0 || !after.DeletedAt.Valid || after.Password != user.Password {
		t.Fatalf("rejected restoration changed identity: %#v", after)
	}
	var links int64
	if err := db.Model(&authgorm.UserRoleBinding{}).Where("user_id = ?", user.ID).Count(&links).Error; err != nil || links != 0 {
		t.Fatalf("cleared bindings were recreated: count=%d err=%v", links, err)
	}
	version, err := authgorm.NewAccessVersions(db).Current(context.Background(), user.ID)
	if err != nil || version != 7 {
		t.Fatalf("retained authorization version = %d, %v", version, err)
	}
}

func TestSeedAdminCountErrorDoesNotRewriteActiveAdministrator(t *testing.T) {
	db, conf, user, _ := seedLifecycleFixture(t)
	failure := errors.New("administrator count failed")
	const callback = "test:seed-lifecycle-count-failure"
	if err := db.Callback().Query().Before("gorm:query").Register(callback, func(query *gorm.DB) {
		if query.Statement.Table == "users" {
			query.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	err := db.Transaction(func(tx *gorm.DB) error { return identitygorm.SeedAdminUser(tx, conf) })
	if removeErr := db.Callback().Query().Remove(callback); removeErr != nil {
		t.Fatal(removeErr)
	}
	if !errors.Is(err, failure) {
		t.Fatalf("seed error = %v, want count failure", err)
	}
	var after identitygorm.UserModel
	if err := db.First(&after, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.Password != user.Password || after.Status != 1 {
		t.Fatalf("count failure rewrote active administrator: %#v", after)
	}
}

func TestSeedAdminPreservesActiveAdministratorPassword(t *testing.T) {
	db, conf, user, _ := seedLifecycleFixture(t)
	if err := db.Transaction(func(tx *gorm.DB) error { return identitygorm.SeedAdminUser(tx, conf) }); err != nil {
		t.Fatal(err)
	}
	var after identitygorm.UserModel
	if err := db.First(&after, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.Password != user.Password || after.Status != 1 {
		t.Fatalf("active administrator rewritten by seed: %#v", after)
	}
	version, err := authgorm.NewAccessVersions(db).Current(context.Background(), user.ID)
	if err != nil || version != 7 {
		t.Fatalf("active administrator version = %d, %v", version, err)
	}
}

func TestSeedAdminDoesNotRestoreAnonymizedTombstone(t *testing.T) {
	db, conf, user, _ := seedLifecycleFixture(t)
	if err := db.Delete(&user).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.Unscoped().Model(&identitygorm.UserModel{}).Where("id = ?", user.ID).Updates(map[string]any{
		"anonymized_at": now,
		"status":        0,
	}).Error; err != nil {
		t.Fatal(err)
	}
	// Even if an anonymized tombstone somehow retains the configured username, SeedAdminUser must not restore it.
	_ = db.Transaction(func(tx *gorm.DB) error { return identitygorm.SeedAdminUser(tx, conf) })
	var after identitygorm.UserModel
	if err := db.Unscoped().First(&after, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !after.DeletedAt.Valid || after.AnonymizedAt == nil || after.Password != user.Password {
		t.Fatalf("SeedAdminUser mutated anonymized tombstone: %#v", after)
	}
}

func invalidSeedPasswordCases() []struct {
	name     string
	password string
} {
	return []struct {
		name     string
		password string
	}{
		{name: "weak 2-category", password: "abcdefgh12"},
		{name: "short 7 ASCII", password: "Aa1!567"},
		{name: "short 7 multibyte", password: "Aa1!界界界"},
		{name: "whitespace", password: "Aa1! 5678"},
		{name: "control char", password: "Aa1!\t5678"},
		{name: "contains username case-insensitive", password: "My_SEED-LIFECYCLE_1!"},
		{name: "oversized 73 bytes", password: "Aa1!" + strings.Repeat("b", 69)},
	}
}

func TestSeedAdminCreateRejectsInvalidPasswordWithoutWrites(t *testing.T) {
	for _, tc := range invalidSeedPasswordCases() {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.OpenIsolatedSQLite(t)
			if err := db.AutoMigrate(&identitygorm.UserModel{}, &authgorm.Role{}, &authgorm.UserRoleBinding{}, &authgorm.UserAccessVersion{}); err != nil {
				t.Fatal(err)
			}
			role := authgorm.Role{Name: "Administrator", Code: "admin", Status: 1}
			if err := db.Create(&role).Error; err != nil {
				t.Fatal(err)
			}
			conf := &platformconfig.Config{}
			conf.Admin.Username = "seed-lifecycle"
			conf.Admin.Password = tc.password
			conf.Admin.Email = "seed-lifecycle@example.com"

			if err := db.Transaction(func(tx *gorm.DB) error {
				return identitygorm.SeedAdminUser(tx, conf)
			}); err == nil {
				t.Fatalf("SeedAdminUser accepted invalid password %q", tc.password)
			}

			var userCount, roleLinkCount int64
			if err := db.Unscoped().Model(&identitygorm.UserModel{}).Count(&userCount).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&authgorm.UserRoleBinding{}).Count(&roleLinkCount).Error; err != nil {
				t.Fatal(err)
			}
			if userCount != 0 || roleLinkCount != 0 {
				t.Fatalf("invalid seed password wrote rows: users=%d user_role_bindings=%d", userCount, roleLinkCount)
			}
		})
	}
}

func TestSeedAdminRestoreRejectsInvalidPasswordWithoutMutation(t *testing.T) {
	for _, tc := range invalidSeedPasswordCases() {
		t.Run(tc.name, func(t *testing.T) {
			db, conf, user, _ := seedLifecycleFixture(t)
			if err := db.Model(&user).UpdateColumn("status", 0).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Delete(&user).Error; err != nil {
				t.Fatal(err)
			}
			conf.Admin.Password = tc.password

			if err := db.Transaction(func(tx *gorm.DB) error {
				return identitygorm.SeedAdminUser(tx, conf)
			}); err == nil {
				t.Fatalf("SeedAdminUser restored soft-deleted admin with invalid password %q", tc.password)
			}

			var after identitygorm.UserModel
			if err := db.Unscoped().First(&after, user.ID).Error; err != nil {
				t.Fatal(err)
			}
			if after.Status != 0 || !after.DeletedAt.Valid || after.Password != user.Password {
				t.Fatalf("rejected restoration mutated user: %#v", after)
			}
			version, err := authgorm.NewAccessVersions(db).Current(context.Background(), user.ID)
			if err != nil || version != 7 {
				t.Fatalf("retained authorization version = %d, %v", version, err)
			}
		})
	}
}

func TestSeedAdminPersistsCost12HashOnCreateAndRestore(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		db := testutil.OpenIsolatedSQLite(t)
		if err := db.AutoMigrate(&identitygorm.UserModel{}, &authgorm.Role{}, &authgorm.UserRoleBinding{}, &authgorm.UserAccessVersion{}); err != nil {
			t.Fatal(err)
		}
		role := authgorm.Role{Name: "Administrator", Code: "admin", Status: 1}
		if err := db.Create(&role).Error; err != nil {
			t.Fatal(err)
		}
		conf := &platformconfig.Config{}
		conf.Admin.Username = "seed-create"
		conf.Admin.Password = "Str0ng#Create26"
		conf.Admin.Email = "seed-create@example.com"

		if err := db.Transaction(func(tx *gorm.DB) error {
			return identitygorm.SeedAdminUser(tx, conf)
		}); err != nil {
			t.Fatalf("SeedAdminUser create error = %v", err)
		}

		var created identitygorm.UserModel
		if err := db.Where("username = ?", conf.Admin.Username).First(&created).Error; err != nil {
			t.Fatal(err)
		}
		cost, err := bcrypt.Cost([]byte(created.Password))
		if err != nil {
			t.Fatalf("bcrypt.Cost() error = %v", err)
		}
		if cost != identitypassword.DefaultCost {
			t.Fatalf("created admin bcrypt cost = %d, want %d", cost, identitypassword.DefaultCost)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(created.Password), []byte(conf.Admin.Password)); err != nil {
			t.Fatalf("created admin password hash mismatch: %v", err)
		}
		var links int64
		if err := db.Model(&authgorm.UserRoleBinding{}).Where("user_id = ? AND role_id = ? AND scope_type = ? AND organization_id = 0", created.ID, role.ID, "global").Count(&links).Error; err != nil || links != 1 {
			t.Fatalf("created admin role links = %d, err = %v", links, err)
		}
	})

	t.Run("restore", func(t *testing.T) {
		db, conf, user, _ := seedLifecycleFixture(t)
		if err := db.Model(&user).UpdateColumn("status", 0).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Delete(&user).Error; err != nil {
			t.Fatal(err)
		}
		conf.Admin.Password = "Str0ng#Restor26"

		if err := db.Transaction(func(tx *gorm.DB) error {
			return identitygorm.SeedAdminUser(tx, conf)
		}); err != nil {
			t.Fatalf("SeedAdminUser restore error = %v", err)
		}

		var restored identitygorm.UserModel
		if err := db.First(&restored, user.ID).Error; err != nil {
			t.Fatal(err)
		}
		if restored.Status != 1 || restored.DeletedAt.Valid {
			t.Fatalf("restored admin not active: %#v", restored)
		}
		cost, err := bcrypt.Cost([]byte(restored.Password))
		if err != nil {
			t.Fatalf("bcrypt.Cost() error = %v", err)
		}
		if cost != identitypassword.DefaultCost {
			t.Fatalf("restored admin bcrypt cost = %d, want %d", cost, identitypassword.DefaultCost)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(restored.Password), []byte(conf.Admin.Password)); err != nil {
			t.Fatalf("restored admin password hash mismatch: %v", err)
		}
	})
}

func TestSeedAdminSkipsWeakPasswordWhenActiveAdminExists(t *testing.T) {
	for _, weak := range []string{"weak", "seed-lifecycle", "Aa1! 5678", "Aa1!" + strings.Repeat("b", 69)} {
		t.Run(weak, func(t *testing.T) {
			db, conf, user, _ := seedLifecycleFixture(t)
			conf.Admin.Password = weak

			if err := db.Transaction(func(tx *gorm.DB) error {
				return identitygorm.SeedAdminUser(tx, conf)
			}); err != nil {
				t.Fatalf("SeedAdminUser failed despite existing active admin: %v", err)
			}

			var after identitygorm.UserModel
			if err := db.First(&after, user.ID).Error; err != nil {
				t.Fatal(err)
			}
			if after.Password != user.Password || after.Status != 1 {
				t.Fatalf("existing active admin modified: %#v", after)
			}
			version, err := authgorm.NewAccessVersions(db).Current(context.Background(), user.ID)
			if err != nil || version != 7 {
				t.Fatalf("active admin version = %d, %v", version, err)
			}
		})
	}
}
