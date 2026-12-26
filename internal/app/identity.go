package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	authgorm "admin/internal/authorization/adapters/gorm"
	authapplication "admin/internal/authorization/application"
	authdomain "admin/internal/authorization/domain"
	identitygorm "admin/internal/identity/adapters/gorm"
	identityhttp "admin/internal/identity/adapters/http"
	identityjwt "admin/internal/identity/adapters/jwt"
	identitymail "admin/internal/identity/adapters/mail"
	identityobjectstorage "admin/internal/identity/adapters/objectstorage"
	identitypassword "admin/internal/identity/adapters/password"
	identityredis "admin/internal/identity/adapters/redis"
	identityapplication "admin/internal/identity/application"
	identitydomain "admin/internal/identity/domain"
	navigationmodule "admin/internal/navigation"
	"admin/internal/organization"
	platformconfig "admin/internal/platform/config"
	platformdatabase "admin/internal/platform/database"
	"admin/internal/routecatalog"
	"admin/internal/uploadsecurity"
	"go.uber.org/zap"
)

type identityCore struct {
	repository *identitygorm.Repository
	directory  *identityapplication.DirectoryService
}

func newIdentityCore(resources Resources) identityCore {
	repository := identitygorm.NewRepository(resources.DB)
	return identityCore{repository: repository, directory: identityapplication.NewDirectoryService(repository)}
}

type identityComposition struct {
	service           *identityapplication.Service
	users             *identityapplication.UserService
	adminUsers        *identityapplication.AdminUserService
	context           *identityapplication.ContextService
	avatars           *identityapplication.AvatarService
	store             *identityredis.Store
	emailVerification *identityapplication.EmailVerifyService
	repository        identityapplication.UserRepository
}

type identityAdminOrganizations interface {
	identityapplication.AdminOrganizationReader
	identityapplication.UserOrganizationCleaner
}

func newIdentityComposition(resources Resources, config platformconfig.Config, authorization *authapplication.Service, navigation identityapplication.NavigationReader, core identityCore, organizations identityAdminOrganizations) (identityComposition, error) {
	store := identityredis.NewStore(resources.Redis)
	tokens := identityjwt.NewService(identityjwt.Config{
		Secret:            config.Jwt.Secret,
		AccessExpireMins:  config.Jwt.Expire,
		RefreshExpireMins: config.Jwt.RefreshExpire,
	})
	authorizationReader := identityAuthorization{authorization: authorization}
	service := identityapplication.NewService(
		core.repository,
		store,
		identitypassword.Bcrypt{},
		store,
		store,
		authorizationReader,
		tokens,
	)
	emailVerification := identityapplication.NewEmailVerifyService(core.repository, platformdatabase.NewTransactionRunner(resources.DB), identityapplication.EmailVerifyOptions{Users: core.repository})
	var emailSender identityapplication.VerificationEmailSender
	if config.SMTP.Enabled {
		sender, err := identitymail.NewSender(config.SMTP, config.BrowserSession.Origin)
		if err != nil {
			return identityComposition{}, fmt.Errorf("build identity SMTP sender: %w", err)
		}
		emailSender = sender
		service.SetEmailVerifier(emailVerification, sender)
		emailVerification.ConfigureSender(sender)
	}
	orgRepository := organization.NewGORMRepository(resources.DB)
	access := &identityAccessManager{
		authorization: authorization,
		versions:      authgorm.NewAccessVersions(resources.DB),
		orgScope:      organization.NewScopeReader(orgRepository, organization.NewHierarchy(orgRepository)),
	}
	users := identityapplication.NewUserService(core.repository, identitypassword.Bcrypt{}, platformdatabase.NewTransactionRunner(resources.DB), access)
	adminUsers := identityapplication.NewAdminUserService(core.repository, access, organizations, platformdatabase.NewTransactionRunner(resources.DB))
	if emailSender != nil {
		users.SetEmailVerifier(emailVerification, emailSender)
	}
	var avatarCleaner identityapplication.TrustedAvatarCleaner
	if resources.MinIO != nil {
		avatarCleaner = identityobjectstorage.New(resources.MinIO)
	}
	users.ConfigureLifecycle(access, organizations, avatarCleaner, adminUsers, identityLifecycleLogger{logger: resources.Logger})
	contextService := identityapplication.NewContextService(core.repository, authorizationReader, navigation)
	avatars := newAvatarService(resources, core.repository)
	return identityComposition{service: service, users: users, adminUsers: adminUsers, context: contextService, avatars: avatars, store: store, emailVerification: emailVerification, repository: core.repository}, nil
}
func identityDescriptors(composition identityComposition, config platformconfig.Config) []routecatalog.Descriptor {
	routes := identityhttp.RoutesWithEmailVerify(composition.service, composition.users, composition.context, composition.avatars, composition.store, config.FileUpload.AvatarMaxSizeMB, identityhttp.BrowserSessionConfig{Origin: config.BrowserSession.Origin, Secure: !config.BrowserSession.AllowLoopbackHTTP || !strings.HasPrefix(config.BrowserSession.Origin, "http://")}, composition.emailVerification)
	return append(routes, identityhttp.AdminUserRoutes(composition.adminUsers)...)
}

type identityAuthorization struct{ authorization *authapplication.Service }

func (adapter identityAuthorization) EnsureVersion(ctx context.Context, userID uint) (int, error) {
	return adapter.authorization.EnsureAccessVersion(ctx, userID)
}

func (adapter identityAuthorization) Snapshot(ctx context.Context, userID uint) (identitydomain.AccessSnapshot, error) {
	snapshot, err := adapter.authorization.Snapshot(ctx, authdomain.Principal{UserID: userID})
	if err != nil {
		if errors.Is(err, authgorm.ErrAccessVersionNotFound) {
			return identitydomain.AccessSnapshot{}, errors.Join(identityapplication.ErrAuthorizationVersionMissing, err)
		}
		return identitydomain.AccessSnapshot{}, err
	}
	return identitydomain.AccessSnapshot{Roles: append([]string(nil), snapshot.Roles...), Permissions: append([]string(nil), snapshot.Permissions...), Version: snapshot.Version}, nil
}

var _ identityapplication.AuthorizationReader = identityAuthorization{}

type identityNavigation struct{ navigation *navigationmodule.Service }

func (adapter identityNavigation) UserMenus(ctx context.Context, userID uint) ([]identitydomain.Menu, error) {
	menus, err := adapter.navigation.UserMenus(ctx, userID)
	if err != nil {
		return nil, err
	}
	return identityMenus(menus), nil
}

func identityMenus(menus []navigationmodule.MenuDetail) []identitydomain.Menu {
	result := make([]identitydomain.Menu, len(menus))
	for index, menu := range menus {
		result[index] = identitydomain.Menu{ID: menu.ID, ParentID: menu.ParentID, Name: menu.Name, Path: menu.Path, Component: menu.Component, Icon: menu.Icon, PermissionCode: menu.PermissionCode, Sort: menu.Sort, Type: menu.Type, Status: menu.Status, Children: identityMenus(menu.Children)}
	}
	return result
}

var _ identityapplication.NavigationReader = identityNavigation{}

type identityAccessManager struct {
	authorization *authapplication.Service
	versions      *authgorm.AccessVersions
	orgScope      organization.ScopeReader
}

func (adapter *identityAccessManager) UserScope(ctx context.Context, userID uint, permCode string) (identitydomain.UserScope, error) {
	scope, err := adapter.authorization.ResolveUserScope(ctx, authdomain.Principal{UserID: userID}, permCode)
	if err != nil {
		return identitydomain.UserScope{}, err
	}
	return identitydomain.UserScope{All: scope.All, UserIDs: append([]uint(nil), scope.UserIDs...)}, nil
}

func (adapter *identityAccessManager) ManagementUserScope(ctx context.Context, userID uint, permCode string) (identitydomain.UserScope, error) {
	scope, err := adapter.authorization.ResolveUserManageScope(ctx, authdomain.Principal{UserID: userID}, permCode)
	if err != nil {
		return identitydomain.UserScope{}, err
	}
	return identitydomain.UserScope{All: scope.All, UserIDs: scope.UserIDs}, nil
}

func (adapter *identityAccessManager) IncrementVersions(ctx context.Context, userIDs []uint) error {
	return adapter.versions.Increment(ctx, userIDs)
}

func (adapter *identityAccessManager) IsProtectedUser(ctx context.Context, operatorID, targetID uint) (bool, error) {
	var protected []uint
	err := adapter.orgScope.WithLockedHierarchy(ctx, func(lockedCtx context.Context) error {
		if err := adapter.versions.LockExisting(lockedCtx, []uint{targetID}); err != nil {
			return err
		}
		var err error
		protected, err = adapter.authorization.ProtectedUserIDs(lockedCtx, []uint{operatorID, targetID})
		return err
	})
	if err != nil {
		return false, err
	}
	for _, userID := range protected {
		if userID == targetID {
			return true, nil
		}
	}
	return false, nil
}

func (adapter *identityAccessManager) UserBindings(ctx context.Context, operatorID uint, viewPermCode string, userIDs []uint) (identityapplication.UserBindingsFact, error) {
	view, err := adapter.authorization.UserBindingViews(ctx, operatorID, viewPermCode, userIDs)
	if err != nil {
		return identityapplication.UserBindingsFact{}, err
	}
	bindings := make([]identityapplication.UserRoleBindingFact, len(view.Bindings))
	for index, item := range view.Bindings {
		bindings[index] = identityapplication.UserRoleBindingFact{
			UserID:           item.UserID,
			RoleID:           item.RoleID,
			RoleCode:         item.RoleCode,
			RoleName:         item.RoleName,
			RoleStatus:       item.RoleStatus,
			RoleScopeLevel:   string(item.RoleScopeLevel),
			ScopeType:        string(item.ScopeType),
			OrganizationID:   item.OrganizationID,
			OrganizationName: item.OrganizationName,
			Manageable:       item.Manageable,
		}
	}
	meta := make(map[uint]identityapplication.UserBindingMeta, len(view.Meta))
	for userID, item := range view.Meta {
		meta[userID] = identityapplication.UserBindingMeta{
			HasUnmanaged: item.HasUnmanaged,
			Protected:    item.Protected,
		}
	}
	return identityapplication.UserBindingsFact{Bindings: bindings, Meta: meta}, nil
}

func (adapter *identityAccessManager) EnsureVersions(ctx context.Context, userIDs []uint) (map[uint]int, error) {
	return adapter.versions.EnsureMany(ctx, userIDs)
}

func (adapter *identityAccessManager) ClearUserBindings(ctx context.Context, userID uint) error {
	return adapter.authorization.ClearUserBindings(ctx, userID)
}

type identityLifecycleLogger struct{ logger *zap.Logger }

func (adapter identityLifecycleLogger) WarnAvatarCleanupFailed(userID uint) {
	if adapter.logger == nil {
		return
	}
	adapter.logger.Error("identity anonymized user avatar cleanup failed",
		zap.String("component", "identity"),
		zap.Uint("user_id", userID),
		zap.String("error_code", "avatar_cleanup_failed"),
	)
}

var _ identityapplication.AdminAuthorizationReader = (*identityAccessManager)(nil)

func runEmailVerifyCleanup(ctx context.Context, service *identityapplication.EmailVerifyService, logger *zap.Logger) {
	cleanup := func() {
		if service == nil {
			return
		}
		if err := service.Cleanup(ctx); err != nil && ctx.Err() == nil && logger != nil {
			logger.Warn("identity email verification cleanup deferred", zap.String("component", "identity"), zap.String("error_code", "email_verification_cleanup_failed"))
		}
	}
	cleanup()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup()
		}
	}
}

var _ identityapplication.AccessManager = (*identityAccessManager)(nil)
var _ identityapplication.UserRoleCleaner = (*identityAccessManager)(nil)

func newAvatarService(resources Resources, users identityapplication.AvatarRepository) *identityapplication.AvatarService {
	return identityapplication.NewAvatarService(
		avatarValidator{validator: uploadsecurity.NewAvatarValidator()},
		identityobjectstorage.New(resources.MinIO),
		users,
		nil,
	)
}

type avatarValidator struct {
	validator uploadsecurity.Validator
}

func (adapter avatarValidator) Validate(ctx context.Context, input identityapplication.AvatarValidationInput) (identityapplication.AvatarValidationResult, error) {
	result, err := adapter.validator.Validate(ctx, uploadsecurity.Input{Purpose: uploadsecurity.PurposeAvatar, FileName: input.FileName, DeclaredMIME: input.DeclaredMIME, Size: input.Size, MaxBytes: input.MaxBytes, Reader: input.Reader})
	if err != nil {
		return identityapplication.AvatarValidationResult{}, mapAvatarError(err)
	}
	return identityapplication.AvatarValidationResult{FileName: result.FileName, Size: result.Size, DetectedMIME: result.DetectedMIME, CanonicalMIME: result.CanonicalMIME, CanonicalExtension: result.CanonicalExtension, ContentSHA256: result.ContentSHA256, PolicyVersion: result.PolicyVersion, Reader: result.Reader}, nil
}

func mapAvatarError(err error) error {
	if err == nil {
		return nil
	}
	if code, ok := uploadsecurity.CodeOf(err); ok {
		return identityapplication.NewAvatarError(string(code), err)
	}
	return err
}

var _ identityapplication.AvatarValidator = avatarValidator{}
