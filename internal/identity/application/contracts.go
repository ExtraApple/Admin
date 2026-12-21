package application

import (
	"context"
	"errors"
	"time"

	"admin/internal/identity/domain"
)

type UserRepository interface {
	FindByUsername(context.Context, string) (domain.User, error)
	FindByID(context.Context, uint) (domain.User, error)
	ExistsIdentityConflict(context.Context, string, string) (bool, error)
	Create(context.Context, *domain.User) error
}

// UserDisplayNameReader resolves display names for historical user IDs,
// including soft-deleted accounts, without exposing credentials or PII.
type UserDisplayNameReader interface {
	LookupDisplayNamesByIDs(context.Context, []uint) (map[uint]string, error)
}

// DirectoryUserRecord is the narrow persistence result used only by the
// Identity directory application service. It contains no object key, legacy
// avatar URL, ORM model, or storage client.
type DirectoryUserRecord struct {
	ID            uint
	Username      string
	Nickname      string
	Email         string
	Role          string
	Status        int
	AvatarTrusted bool
}

// DirectoryRepository supplies only the fields needed to build public user
// directory values and the user IDs needed by cross-module invalidation.
type DirectoryRepository interface {
	ListUsersByIDs(context.Context, []uint) ([]DirectoryUserRecord, error)
	ListUserIDs(context.Context) ([]uint, error)
}

// UserDirectory is the Identity-owned user read capability consumed by other
// modules. Implementations return only safe, public directory values.
type UserDirectory interface {
	ListUsersByIDs(context.Context, []uint) ([]domain.DirectoryUser, error)
	ListUserIDs(context.Context) ([]uint, error)
}

// ManagementUserRecord distinguishes retained soft-deleted references without
// widening the public user directory or exposing identity attributes.
type ManagementUserRecord struct {
	ID      uint
	Deleted bool
}

// UserManagementReader returns current, ID-ordered locked identity facts inside
// a caller transaction, including retained soft-deleted rows. The public
// UserDirectory remains live-only and must not be used for lifecycle decisions.
type UserManagementReader interface {
	ManagementUsersByIDs(context.Context, []uint) ([]ManagementUserRecord, error)
}

type UserChanges struct {
	Nickname             *string
	Email                *string
	PendingEmail         *string
	ClearEmailVerifiedAt bool
	Role                 *string
	Status               *int
}

type UserManagementRepository interface {
	UserRepository
	UserLockRepository
	EmailExists(context.Context, string, uint) (bool, error)
	Update(context.Context, uint, UserChanges) error
	UpdatePassword(context.Context, uint, string) error
	RevokeEmailTokens(context.Context, uint, time.Time) error
	Delete(context.Context, uint) error
	LockByIDUnscoped(context.Context, uint) (domain.User, error)
	Restore(context.Context, uint) error
	Anonymize(context.Context, uint, AnonymizeUserMutation) error
}

type AnonymizeUserMutation struct {
	Username     string
	Email        string
	Password     string
	AnonymizedAt time.Time
}

// UserRoleCleaner deletes all role bindings for a user within the caller's transaction.
type UserRoleCleaner interface {
	ClearUserBindings(context.Context, uint) error
}

// UserOrganizationCleaner deletes all organization memberships for a user within the caller's transaction.
type UserOrganizationCleaner interface {
	ClearUserOrganizations(context.Context, uint) error
}

// TrustedAvatarCleaner deletes a verified system-generated avatar object after commit.
type TrustedAvatarCleaner interface {
	Delete(context.Context, string, string) error
}

// AdminUserProjector projects a restored domain.User into the desensitized AdminUser view.
type AdminUserProjector interface {
	ProjectUser(context.Context, uint, string, domain.User) (AdminUser, error)
}

// LifecycleLogger records controlled post-commit cleanup warnings without leaking storage metadata.
type LifecycleLogger interface {
	WarnAvatarCleanupFailed(userID uint)
}

type UserLockRepository interface {
	FindByIDForUpdate(context.Context, uint) (domain.User, error)
}

type TransactionRunner interface {
	Run(context.Context, func(context.Context) error) error
}

type AccessManager interface {
	UserScope(context.Context, uint, string) (domain.UserScope, error)
	ManagementUserScope(context.Context, uint, string) (domain.UserScope, error)
	IncrementVersions(context.Context, []uint) error
	EnsureVersions(context.Context, []uint) (map[uint]int, error)
	IsProtectedUser(context.Context, uint, uint) (bool, error)
}

type CaptchaVerifier interface {
	Verify(context.Context, string, string) bool
}

type PasswordHasher interface {
	Compare(string, string) error
	Hash(string) (string, error)
}

type LoginAttemptStore interface {
	IsLocked(context.Context, string) (time.Duration, bool, error)
	RecordFailure(context.Context, string) (int, error)
	Lock(context.Context, string, time.Duration) error
	Clear(context.Context, string) error
}

// ErrAuthorizationVersionMissing excludes database and other infrastructure failures.
var ErrAuthorizationVersionMissing = errors.New("authorization version missing")

type AuthorizationReader interface {
	EnsureVersion(context.Context, uint) (int, error)
	Snapshot(context.Context, uint) (domain.AccessSnapshot, error)
}

type TokenService interface {
	// Prepare fixes identifiers and deadlines without signing. Recovery never
	// calls it: only an uncommitted current credential needs fresh material.
	Prepare(context.Context, TokenIssue) (TokenIssue, error)
	Issue(context.Context, TokenIssue) (TokenPair, error)
	Parse(context.Context, string) (TokenClaims, error)
	// ParseRefresh verifies the signature/bindings but exposes expiration so only
	// an already committed attempt can recover after its predecessor expires.
	ParseRefresh(context.Context, string) (TokenClaims, error)
}

// NavigationReader supplies only the user-visible menu value tree.
type NavigationReader interface {
	UserMenus(context.Context, uint) ([]domain.Menu, error)
}

// OrganizationReader supplies only organization membership facts needed by
// Identity user-management policies; persistence types remain private.
type OrganizationReader interface {
	MemberOrganizationIDs(context.Context, uint) ([]uint, error)
	ExistingUserIDs(context.Context, []uint) ([]uint, error)
}
type EmailVerificationConfirmation struct {
	Conflict bool
}

type EmailVerificationRepository interface {
	CountIssuedSince(context.Context, uint, time.Time) (int, error)
	IssueCredential(context.Context, domain.EmailVerificationCredential, time.Time, int) (bool, error)
	ReplaceActive(context.Context, domain.EmailVerificationCredential) error
	InvalidateActive(context.Context, uint, string, time.Time) error
	CancelPending(context.Context, uint, string, time.Time) (bool, error)
	Confirm(context.Context, uint, string, time.Time) (EmailVerificationConfirmation, error)
	DeleteTerminalBefore(context.Context, time.Time) error
}

type EmailVerificationIssuer interface {
	Issue(context.Context, uint, string) (string, error)
	Invalidate(context.Context, uint, string) error
}

type VerificationEmailSender interface {
	SendVerification(context.Context, string, string) error
}
