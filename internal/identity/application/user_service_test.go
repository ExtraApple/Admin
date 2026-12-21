package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	passwordadapter "admin/internal/identity/adapters/password"
	"admin/internal/identity/application"
	"admin/internal/identity/domain"
	"golang.org/x/crypto/bcrypt"
)

type managementRepositoryFake struct {
	userRepositoryFake
	password          string
	changes           application.UserChanges
	deleted           bool
	emailExists       bool
	emailExistsValues []bool
	updateErr         error
	identityConflict       bool
	identityConflictValues []bool
	createErr              error
	created                domain.User
	createCalls            int
	lockCalls         int
}

func (fake *managementRepositoryFake) FindByIDForUpdate(_ context.Context, _ uint) (domain.User, error) {
	fake.lockCalls++
	return fake.user, nil
}

func (fake *managementRepositoryFake) EmailExists(_ context.Context, _ string, _ uint) (bool, error) {
	if len(fake.emailExistsValues) > 0 {
		exists := fake.emailExistsValues[0]
		fake.emailExistsValues = fake.emailExistsValues[1:]
		return exists, nil
	}
	return fake.emailExists, nil
}
func (fake *managementRepositoryFake) ExistsIdentityConflict(_ context.Context, _, _ string) (bool, error) {
	if len(fake.identityConflictValues) > 0 {
		exists := fake.identityConflictValues[0]
		fake.identityConflictValues = fake.identityConflictValues[1:]
		return exists, nil
	}
	return fake.identityConflict, nil
}
func (fake *managementRepositoryFake) Create(_ context.Context, user *domain.User) error {
	fake.createCalls++
	if fake.createErr != nil {
		return fake.createErr
	}
	user.ID = 88
	fake.created = *user
	return nil
}
func (fake *managementRepositoryFake) Update(_ context.Context, _ uint, changes application.UserChanges) error {
	if fake.updateErr != nil {
		return fake.updateErr
	}
	fake.changes = changes
	if changes.Email != nil {
		fake.user.Email = *changes.Email
	}
	if changes.PendingEmail != nil {
		fake.user.PendingEmail = *changes.PendingEmail
	}
	if changes.ClearEmailVerifiedAt {
		fake.user.EmailVerifiedAt = nil
	}
	return nil
}
func (fake *managementRepositoryFake) UpdatePassword(_ context.Context, _ uint, password string) error {
	fake.password = password
	return nil
}
func (fake *managementRepositoryFake) RevokeEmailTokens(context.Context, uint, time.Time) error {
	return nil
}
func (fake *managementRepositoryFake) Delete(context.Context, uint) error {
	fake.deleted = true
	return nil
}
func (fake *managementRepositoryFake) LockByIDUnscoped(_ context.Context, _ uint) (domain.User, error) {
	fake.lockCalls++
	return fake.user, nil
}
func (fake *managementRepositoryFake) Restore(context.Context, uint) error {
	return nil
}
func (fake *managementRepositoryFake) Anonymize(context.Context, uint, application.AnonymizeUserMutation) error {
	return nil
}

type transactionFake struct{ calls int }

func (fake *transactionFake) Run(ctx context.Context, callback func(context.Context) error) error {
	fake.calls++
	return callback(ctx)
}

type accessManagementFake struct {
	incremented   []uint
	scope         domain.UserScope
	managementScope *domain.UserScope
	versions        map[uint]int
	ensureErr       error
	administrator bool
}

func (fake *accessManagementFake) UserScope(context.Context, uint, string) (domain.UserScope, error) {
	if fake.scope.All || fake.scope.UserIDs != nil {
		return fake.scope, nil
	}
	return domain.UserScope{All: true}, nil
}
func (fake *accessManagementFake) ManagementUserScope(ctx context.Context, userID uint, permCode string) (domain.UserScope, error) {
	if fake.managementScope != nil {
		return *fake.managementScope, nil
	}
	return fake.UserScope(ctx, userID, permCode)
}
func (fake *accessManagementFake) IncrementVersions(_ context.Context, ids []uint) error {
	fake.incremented = append([]uint(nil), ids...)
	return nil
}
func (fake *accessManagementFake) EnsureVersions(_ context.Context, ids []uint) (map[uint]int, error) {
	if fake.ensureErr != nil {
		return nil, fake.ensureErr
	}
	result := make(map[uint]int, len(ids))
	for _, id := range ids {
		if fake.versions != nil && fake.versions[id] > 0 {
			result[id] = fake.versions[id]
		} else {
			result[id] = 1
		}
	}
	return result, nil
}
func (fake *accessManagementFake) IsProtectedUser(context.Context, uint, uint) (bool, error) {
	return fake.administrator, nil
}
func TestUserServiceChangesPasswordAndInvalidatesAccessVersion(t *testing.T) {
	repository := &managementRepositoryFake{userRepositoryFake: userRepositoryFake{user: domain.User{ID: 7, Password: "old-hash", Status: 1}}}
	transactions := &transactionFake{}
	access := &accessManagementFake{}
	service := application.NewUserService(repository, passwordFake{}, transactions, access)
	err := service.ChangePassword(context.Background(), 7, application.ChangePasswordRequest{OldPassword: "OldPass123!", NewPassword: "NewPass123!", ConfirmPassword: "NewPass123!"})
	if err != nil {
		t.Fatalf("ChangePassword() error = %v", err)
	}
	if repository.password != "hash" || transactions.calls != 1 || len(access.incremented) != 1 || access.incremented[0] != 7 {
		t.Fatalf("password change state: password=%q transactions=%d invalidated=%v", repository.password, transactions.calls, access.incremented)
	}
}

func TestUserServiceRejectsDirectAvatarMutation(t *testing.T) {
	repository := &managementRepositoryFake{userRepositoryFake: userRepositoryFake{user: domain.User{ID: 7}}}
	service := application.NewUserService(repository, passwordFake{}, &transactionFake{}, &accessManagementFake{})
	_, err := service.UpdateSelf(context.Background(), 7, application.UpdateSelfRequest{Nickname: "new-name", AvatarPresent: true})
	if err == nil || repository.changes.Nickname != nil {
		t.Fatalf("UpdateSelf() err = %v changes = %#v, want avatar rejection before persistence", err, repository.changes)
	}
}

func TestUserServiceAdminStatusChangeHonorsScopeAndInvalidatesTarget(t *testing.T) {
	repository := &managementRepositoryFake{userRepositoryFake: userRepositoryFake{user: domain.User{ID: 42, Status: 1}}}
	transactions := &transactionFake{}
	access := &accessManagementFake{scope: domain.UserScope{UserIDs: []uint{42}}}
	service := application.NewUserService(repository, passwordFake{}, transactions, access)
	status, err := service.ToggleStatus(context.Background(), 7, 42)
	if err != nil {
		t.Fatalf("ToggleStatus() error = %v", err)
	}
	if status != 0 || repository.changes.Status == nil || *repository.changes.Status != 0 || transactions.calls != 1 || len(access.incremented) != 1 || access.incremented[0] != 42 {
		t.Fatalf("status change state: status=%d changes=%#v transactions=%d invalidated=%v", status, repository.changes, transactions.calls, access.incremented)
	}
}

func TestUserServiceRejectsTargetOutsideOperatorScope(t *testing.T) {
	repository := &managementRepositoryFake{userRepositoryFake: userRepositoryFake{user: domain.User{ID: 42, Status: 1}}}
	access := &accessManagementFake{scope: domain.UserScope{UserIDs: []uint{99}}}
	service := application.NewUserService(repository, passwordFake{}, &transactionFake{}, access)
	if _, err := service.ToggleStatus(context.Background(), 7, 42); err == nil {
		t.Fatal("ToggleStatus() accepted target outside operator scope")
	}
}

func TestUserServiceChangePasswordEnforcesHardenedPolicyAndOrder(t *testing.T) {
	for _, tc := range []struct {
		name        string
		newPassword string
		compareErr  error
		wantField   string
		wantCode    string
	}{
		{"seven multibyte runes", "Aa1!界界界", nil, "password", "IDENTITY_PASSWORD_INVALID"},
		{"ascii whitespace", "Aa1! xyzz", nil, "password", "IDENTITY_PASSWORD_INVALID"},
		{"control character", "Aa1!\t1234", nil, "password", "IDENTITY_PASSWORD_INVALID"},
		{"contains username case-insensitive", "AlicePass1!", nil, "password", "IDENTITY_PASSWORD_INVALID"},
		{"old password mismatch wins over username match", "AlicePass1!", errors.New("wrong old password"), "old_password", "IDENTITY_OLD_PASSWORD_INVALID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repository := &managementRepositoryFake{userRepositoryFake: userRepositoryFake{user: domain.User{ID: 7, Username: "alice", Password: "old-hash", Status: 1}}}
			hasher := &countingPasswordHasher{compareErr: tc.compareErr}
			transactions := &transactionFake{}
			access := &accessManagementFake{}
			service := application.NewUserService(repository, hasher, transactions, access)
			err := service.ChangePassword(context.Background(), 7, application.ChangePasswordRequest{
				OldPassword:     "OldPass1!",
				NewPassword:     tc.newPassword,
				ConfirmPassword: tc.newPassword,
			})
			code, ok := application.CodeOf(err)
			details, _ := application.DetailsOf(err)
			if !ok || code != application.CodeValidationInvalid || len(details.Fields) != 1 || details.Fields[0].Field != tc.wantField || details.Fields[0].ErrorCode != tc.wantCode {
				t.Fatalf("ChangePassword(%s) err=%v code=%q fields=%#v", tc.name, err, code, details.Fields)
			}
			if hasher.calls != 0 || repository.password != "" || transactions.calls != 0 || len(access.incremented) != 0 {
				t.Fatalf("ChangePassword(%s) mutated state: hasher.calls=%d password=%q tx=%d inc=%v", tc.name, hasher.calls, repository.password, transactions.calls, access.incremented)
			}
		})
	}

	t.Run("accepts eight multibyte runes", func(t *testing.T) {
		repository := &managementRepositoryFake{userRepositoryFake: userRepositoryFake{user: domain.User{ID: 7, Username: "alice", Password: "old-hash", Status: 1}}}
		hasher := &countingPasswordHasher{}
		transactions := &transactionFake{}
		access := &accessManagementFake{}
		service := application.NewUserService(repository, hasher, transactions, access)
		if err := service.ChangePassword(context.Background(), 7, application.ChangePasswordRequest{
			OldPassword:     "OldPass1!",
			NewPassword:     "Aa1!界界界界",
			ConfirmPassword: "Aa1!界界界界",
		}); err != nil {
			t.Fatalf("ChangePassword(8 multibyte runes) error = %v", err)
		}
		if hasher.calls != 1 || transactions.calls != 1 || len(access.incremented) != 1 || access.incremented[0] != 7 {
			t.Fatalf("ChangePassword(8 multibyte runes) state: hasher.calls=%d tx=%d inc=%v", hasher.calls, transactions.calls, access.incremented)
		}
	})
}

func TestUserServiceLegacyCurrentAndOldPasswordsRemainUnrestricted(t *testing.T) {
	over72 := "old-" + strings.Repeat("x", 75)
	cases := []struct {
		name      string
		password  string
		hashInput string
	}{
		{"short", "abc12", "abc12"},
		{"whitespace", "old pass", "old pass"},
		{"username", "alice", "alice"},
		{"over 72 bytes", over72, over72[:72]},
	}

	for _, tc := range cases {
		rawHash, err := bcrypt.GenerateFromPassword([]byte(tc.hashInput), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		storedHash := string(rawHash)

		t.Run("change-password/"+tc.name, func(t *testing.T) {
			repository := &managementRepositoryFake{userRepositoryFake: userRepositoryFake{user: domain.User{ID: 7, Username: "alice", Password: storedHash, Status: 1}}}
			transactions := &transactionFake{}
			access := &accessManagementFake{}
			service := application.NewUserService(repository, passwordadapter.Bcrypt{Cost: bcrypt.MinCost}, transactions, access)
			if err := service.ChangePassword(context.Background(), 7, application.ChangePasswordRequest{
				OldPassword:     tc.password,
				NewPassword:     "NewPass9!",
				ConfirmPassword: "NewPass9!",
			}); err != nil {
				t.Fatalf("ChangePassword(old=%s) error = %v", tc.name, err)
			}
			if transactions.calls != 1 || len(access.incremented) != 1 || access.incremented[0] != 7 {
				t.Fatalf("ChangePassword(old=%s) tx=%d inc=%v", tc.name, transactions.calls, access.incremented)
			}
		})

		t.Run("update-self-email/"+tc.name, func(t *testing.T) {
			repository := &managementRepositoryFake{userRepositoryFake: userRepositoryFake{user: domain.User{ID: 7, Username: "alice", Password: storedHash, Email: "old@example.test", EmailVerifiedAt: timePointer(), Status: 1}}}
			issuer := &registrationVerificationIssuerFake{token: "verification-token"}
			sender := &verificationEmailSenderFake{}
			service := application.NewUserService(repository, passwordadapter.Bcrypt{Cost: bcrypt.MinCost}, &transactionFake{}, &accessManagementFake{})
			service.SetEmailVerifier(issuer, sender)
			if _, err := service.UpdateSelf(context.Background(), 7, application.UpdateSelfRequest{
				Email:           "new@example.test",
				CurrentPassword: tc.password,
			}); err != nil {
				t.Fatalf("UpdateSelf(current=%s) error = %v", tc.name, err)
			}
			if issuer.issueCalls != 1 || sender.recipient != "new@example.test" {
				t.Fatalf("UpdateSelf(current=%s) issueCalls=%d recipient=%q", tc.name, issuer.issueCalls, sender.recipient)
			}
		})
	}
}
