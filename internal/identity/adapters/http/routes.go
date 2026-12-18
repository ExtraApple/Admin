package httpadapter

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"reflect"
	"strconv"

	"admin/internal/identity"
	"admin/internal/identity/application"
	"admin/internal/platform/httpresponse"
	"admin/internal/routecatalog"
	"github.com/gin-gonic/gin"
)

type CaptchaGenerator interface {
	GenerateCaptcha() (string, string, error)
}

type captchaResponse struct {
	Data struct {
		CaptchaID    string `json:"captcha_id"`
		CaptchaImage string `json:"captcha_img"`
	} `json:"data"`
}
type userResponse struct {
	Data identity.UserInfo `json:"data"`
}
type loginResponse struct {
	Data identity.LoginResponse `json:"data"`
}
type refreshResponse struct {
	Data identity.RefreshResponse `json:"data"`
}
type avatarUploadPolicyResponse struct {
	Data identity.AvatarUploadPolicy `json:"data"`
}

type routeHandler struct {
	service           *application.Service
	users             *application.UserService
	context           *application.ContextService
	avatars           *application.AvatarService
	emailVerification *application.EmailVerifyService
	captcha           CaptchaGenerator
	avatarMaxBytes    int64
	browser           BrowserSessionConfig
	crossOrigin       *http.CrossOriginProtection
	originError       error
}

func Routes(service *application.Service, users *application.UserService, contextService *application.ContextService, avatars *application.AvatarService, captcha CaptchaGenerator, avatarMaxSizeMB int, browser BrowserSessionConfig) []routecatalog.Descriptor {
	return routesWithEmailVerify(service, users, contextService, avatars, captcha, avatarMaxSizeMB, browser, nil)
}

func RoutesWithEmailVerify(service *application.Service, users *application.UserService, contextService *application.ContextService, avatars *application.AvatarService, captcha CaptchaGenerator, avatarMaxSizeMB int, browser BrowserSessionConfig, verification *application.EmailVerifyService) []routecatalog.Descriptor {
	return routesWithEmailVerify(service, users, contextService, avatars, captcha, avatarMaxSizeMB, browser, verification)
}

func routesWithEmailVerify(service *application.Service, users *application.UserService, contextService *application.ContextService, avatars *application.AvatarService, captcha CaptchaGenerator, avatarMaxSizeMB int, browser BrowserSessionConfig, verification *application.EmailVerifyService) []routecatalog.Descriptor {
	protection := http.NewCrossOriginProtection()
	originError := protection.AddTrustedOrigin(browser.Origin)
	handler := &routeHandler{service: service, users: users, context: contextService, avatars: avatars, emailVerification: verification, captcha: captcha, avatarMaxBytes: int64(avatarMaxSizeMB) * 1024 * 1024, browser: browser, crossOrigin: protection, originError: originError}
	createUser := permissionIdentityRoute(http.MethodPost, "/api/admin/users", "Create User", "admin.users.post", handler.createUser, identity.AdminCreateUserRequest{}, adminUserDetailResponse{})
	createUser.OpenAPI.Description = "仅允许 all 数据范围管理员创建纯用户身份，不写入角色或组织归属，旧 role 列固定写入 user，不触发验证邮件。密码复用共享策略（至少 8 个 Unicode 字符、至多 72 UTF-8 字节、大写/小写/数字/标点或符号四类至少三类、禁止空白与控制字符、禁止包含用户名且忽略大小写，生产默认使用 bcrypt cost=12 存储）；缺失或不足 8 字符的结构性错误返回 400 HTTP_REQUEST_INVALID，业务策略不满足在哈希前返回 422 IDENTITY_VALIDATION_INVALID（password / IDENTITY_PASSWORD_INVALID），非全量范围返回 403 IDENTITY_PERMISSION_DENIED，用户名或邮箱（含待验证与软删唯一约束）冲突返回 409 IDENTITY_CONFLICT。"
	updateUser := permissionIdentityRoute(http.MethodPut, "/api/admin/users/:id", "Update User", "admin.users.id.put", handler.updateUser, identity.AdminUpdateUserRequest{}, userResponse{})
	updateUser.OpenAPI.Description = "管理保护和邮箱禁写先校验；纯昵称变更及合法全同值更新不创建或提升授权版本，旧有效会话保持。真实已接受角色／状态变化仍与资料同事务失效一次；空请求拒绝。旧 role 字段不作为 RBAC 管理身份来源，Kick 和状态翻转不适用资料豁免。"
	restoreUser := permissionIdentityRoute(http.MethodPost, "/api/admin/users/:id/restore", "Restore Deleted User", "admin.users.id.restore.post", handler.restoreUser, nil, adminUserDetailResponse{})
	restoreUser.OpenAPI.Responses[http.StatusNotFound] = routecatalog.ErrorResponse("user was not found", identityUserNotFound())
	restoreUser.OpenAPI.Description = "仅允许 all 数据范围管理员将非本人、非受保护且处于可恢复软删除状态的用户恢复为活跃状态。沿用删除时已提升的授权版本，不复活删前 Token 或未消费邮箱验证凭据，也不恢复软删期间已清理的角色/组织归属；活跃或已匿名化用户返回 409 IDENTITY_CONFLICT，不存在返回 404 IDENTITY_USER_NOT_FOUND。"
	anonymizeUser := permissionIdentityRoute(http.MethodPost, "/api/admin/users/:id/anonymize", "Anonymize Deleted User", "admin.users.id.anonymize.post", handler.anonymizeUser, identity.AdminAnonymizeUserRequest{}, nil)
	anonymizeUser.OpenAPI.Responses[http.StatusNotFound] = routecatalog.ErrorResponse("user was not found", identityUserNotFound())
	anonymizeUser.OpenAPI.Description = "仅允许 all 数据范围管理员对非本人、非受保护且已软删除但尚未匿名化的用户执行不可逆受控匿名化。请求体必填 confirm_username 且须与锁定后的当前用户名精确一致（不匹配返回 422 confirm_username / IDENTITY_CONFIRM_USERNAME_MISMATCH）。事务内清除角色与组织归属、作废未消费邮箱验证凭据、改写唯一键占位释放原用户名与邮箱、清空 PII 与头像元数据、写入 anonymized_at 并提升且保留授权版本；事务提交后受控清理私有 image bucket 中的可信自定义头像，保留 users.id 墓碑以维持审计/文件/消息引用完整。"
	register := identityRoute(http.MethodPost, "/api/register", "Register", routecatalog.Public, handler.register, identity.RegisterRequest{}, userResponse{})
	register.OpenAPI.Description = "New passwords require at least 8 Unicode characters, at most 72 UTF-8 bytes without truncation, at least three of uppercase, lowercase, digit, and punctuation/symbol Unicode categories, no Unicode control or whitespace characters, and must not contain the username (case-insensitive); production hashing uses bcrypt cost 12. Business policy failures return 422 / IDENTITY_VALIDATION_INVALID with password / IDENTITY_PASSWORD_INVALID before hashing; missing fields and below-8-character structural errors remain 400 / HTTP_REQUEST_INVALID."
	changePassword := identityRoute(http.MethodPut, "/api/user/password", "Change Password", routecatalog.Authenticated, handler.changePassword, identity.ChangePasswordRequest{}, nil)
	changePassword.OpenAPI.Description = "New and confirmation passwords require at least 8 Unicode characters; the new password uses the shared policy (at most 72 UTF-8 bytes without truncation, at least three of uppercase, lowercase, digit, and punctuation/symbol Unicode categories, no Unicode control or whitespace characters, and must not contain the current username case-insensitively; production hashing uses bcrypt cost 12). Missing or below-8-character structural errors remain 400 / HTTP_REQUEST_INVALID; business policy failures return 422 / IDENTITY_VALIDATION_INVALID with password / IDENTITY_PASSWORD_INVALID before hashing. Validation preserves exact order: confirmation, stateless format policy, reuse (before user read), user lookup, old-password verification, username exclusion, and hashing. Old passwords remain unrestricted. Password and authorization-version updates commit together; no credentials are issued."
	avatarPolicy := identityRoute(http.MethodGet, "/api/user/avatar-upload-policy", "Get Avatar Upload Policy", routecatalog.Authenticated, handler.avatarUploadPolicy, nil, avatarUploadPolicyResponse{})
	avatarPolicy.OpenAPI.Description = "Read the actual maximum bytes for an avatar source file and normalized output. Multipart overhead is not part of this value."
	for _, status := range []int{http.StatusOK, http.StatusInternalServerError} {
		response := avatarPolicy.OpenAPI.Responses[status]
		response.Headers = append(response.Headers, routecatalog.Header{Name: "Cache-Control", Description: "Do not store deployment-specific avatar upload policy responses.", Required: true, Value: "no-store"})
		avatarPolicy.OpenAPI.Responses[status] = response
	}
	return []routecatalog.Descriptor{
		identityRoute(http.MethodGet, "/api/captcha", "Generate Captcha", routecatalog.Public, handler.captchaHandler, nil, captchaResponse{}),
		register,
		browserSessionRoute("Login", "/api/login", handler.login, identity.LoginRequest{}, loginResponse{}, false),
		browserSessionRoute("Refresh Token", "/api/refresh", handler.refresh, identity.SessionControlRequest{}, refreshResponse{}, true),
		identityRoute(http.MethodGet, "/api/user/context", "Get User Context", routecatalog.Authenticated, handler.initialContext, nil, identity.InitialContextResponse{}),
		avatarContentRoute("/api/avatars/default", "Get Default Avatar", handler.getDefaultAvatar),
		avatarContentRoute("/api/avatars/:user_id", "Get User Avatar", handler.getAvatar),
		identityRoute(http.MethodGet, "/api/user/info", "Get User Info", routecatalog.Authenticated, handler.getInfo, nil, userResponse{}),
		avatarPolicy,
		identityRoute(http.MethodPut, "/api/user/info", "Update User Info", routecatalog.Authenticated, handler.updateSelf, identity.UpdateSelfRequestSchema{}, userResponse{}),
		changePassword,
		identityRoute(http.MethodPost, "/api/user/email-verifications", "Resend Email Verification", routecatalog.Authenticated, handler.resendEmailVerification, nil, nil),
		identityRoute(http.MethodPost, "/api/user/email-verifications/confirm", "Confirm Email Verification", routecatalog.Authenticated, handler.confirmEmailVerification, identity.EmailVerificationRequest{}, userResponse{}),
		identityRoute(http.MethodGet, "/api/user/email-verification-policy", "Get Email Verification Policy", routecatalog.Authenticated, handler.emailVerificationPolicy, nil, identity.EmailVerificationPolicy{}),
		identityRoute(http.MethodPost, "/api/user/email-verifications/cancel", "Cancel Email Verification", routecatalog.Authenticated, handler.cancelEmailVerification, identity.CancelEmailVerificationRequest{}, userResponse{}),
		avatarUploadRoute(handler.uploadAvatar),
		identityRoute(http.MethodDelete, "/api/user/avatar", "Restore Default Avatar", routecatalog.Authenticated, handler.restoreDefaultAvatar, nil, userResponse{}),
		browserSessionRoute("Logout", "/api/user/logout", handler.logout, identity.SessionControlRequest{}, nil, false),
		createUser,
		updateUser,
		permissionIdentityRoute(http.MethodDelete, "/api/admin/users/:id", "Delete User", "admin.users.id.delete", handler.deleteUser, nil, nil),
		permissionIdentityRoute(http.MethodPut, "/api/admin/users/:id/status", "Toggle User Status", "admin.users.id.status.put", handler.toggleStatus, nil, nil),
		permissionIdentityRoute(http.MethodPut, "/api/admin/users/:id/kick", "Kick User", "admin.users.id.kick.put", handler.kickUser, nil, nil),
		restoreUser,
		anonymizeUser,
	}

}

func identityRoute(method, path, name string, access routecatalog.AccessLevel, handler gin.HandlerFunc, request, response any) routecatalog.Descriptor {
	requestBody := routecatalog.RequestBody{Kind: routecatalog.NoBody}
	if request != nil {
		requestBody = routecatalog.RequestBody{Kind: routecatalog.JSONBody, Schema: reflect.TypeOf(request), Required: true}
	}
	responses := map[int]routecatalog.Response{
		http.StatusOK: routecatalog.JSONResponse("success", routecatalog.DataSchemaOf(response)),
	}
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusInternalServerError} {
		responses[status] = identityErrorResponse(status)
	}
	for _, code := range []string{"REQUEST_INVALID", "AVATAR_FIELD_NOT_WRITABLE", "UPLOAD_BODY_INVALID", "UPLOAD_BODY_TOO_LARGE", "UPLOAD_FILE_MISSING", "UPLOAD_MULTIPLE_FILES", "FILE_EMPTY", "FILE_TOO_LARGE", "FILE_TYPE_NOT_ALLOWED", "FILE_TYPE_MISMATCH", "FILE_ENCODING_INVALID", "FILE_CONTENT_INVALID", "IMAGE_DIMENSION_LIMIT", "IMAGE_DECODE_INVALID", "STORAGE_OBJECT_NOT_FOUND", "STORAGE_UNAVAILABLE", "PERSISTENCE_FAILED", "INTERNAL_ERROR"} {
		definition := avatarDefinition(code, nil)
		response, exists := responses[definition.Status]
		if !exists {
			responses[definition.Status] = routecatalog.ErrorResponse(definition.Message, definition)
			continue
		}
		response.Errors = append(response.Errors, definition)
		responses[definition.Status] = response
	}
	return routecatalog.Descriptor{Method: method, Path: path, Access: access, Handler: handler, Name: name, Group: "identity", DefaultAuditCategory: "identity", OpenAPI: routecatalog.Operation{Summary: name, Request: requestBody, Responses: responses}}
}

func permissionIdentityRoute(method, path, name, permission string, handler gin.HandlerFunc, request, response any) routecatalog.Descriptor {
	descriptor := identityRoute(method, path, name, routecatalog.PermissionControlled, handler, request, response)
	descriptor.DefaultPermissionCode = permission
	return descriptor
}

func avatarContentRoute(path, name string, handler gin.HandlerFunc) routecatalog.Descriptor {
	descriptor := identityRoute(http.MethodGet, path, name, routecatalog.Public, handler, nil, struct{}{})
	descriptor.OpenAPI.Responses[http.StatusOK] = routecatalog.Response{Description: "avatar image", Kind: routecatalog.BinaryBody, ContentTypes: []string{"image/jpeg", "image/png"}}
	return descriptor
}

func avatarUploadRoute(handler gin.HandlerFunc) routecatalog.Descriptor {
	descriptor := identityRoute(http.MethodPost, "/api/user/avatar", "Upload Avatar", routecatalog.Authenticated, handler, nil, userResponse{})
	descriptor.OpenAPI.Request = routecatalog.RequestBody{Kind: routecatalog.MultipartBody, Required: true, FileField: "file", FileDescription: "Static JPEG, PNG or WebP avatar; original file and normalized output each respect the avatar upload policy max_bytes; multipart body allows an additional 256 KiB overhead"}
	return descriptor
}

func (handler *routeHandler) captchaHandler(c *gin.Context) {
	if handler.captcha == nil {
		httpresponse.WriteError(c, identityInternal(), nil, nil)
		return
	}
	id, image, err := handler.captcha.GenerateCaptcha()
	if err != nil {
		httpresponse.WriteError(c, identityInternal(), err, nil)
		return
	}
	identitySuccess(c, map[string]string{"captcha_id": id, "captcha_img": image})
}
func (handler *routeHandler) register(c *gin.Context) {
	var request identity.RegisterRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	user, err := handler.service.Register(c.Request.Context(), application.RegisterRequest{Username: request.Username, Password: request.Password, Email: request.Email, Nickname: request.Nickname, CaptchaID: request.CaptchaID, CaptchaCode: request.CaptchaCode})
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, identity.UserInfoFromDomain(user))
}

func (handler *routeHandler) login(c *gin.Context) {
	if !handler.checkBrowser(c) {
		return
	}
	var request identity.LoginRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	previous, _ := c.Cookie(refreshCookieName)
	result, err := handler.service.Login(c.Request.Context(), application.LoginRequest{Username: request.Username, Password: request.Password, CaptchaID: request.CaptchaID, CaptchaCode: request.CaptchaCode, PreviousRefreshToken: previous})
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	handler.setRefreshCookie(c, result.RefreshToken, false)
	identitySuccess(c, identity.LoginResponse{AccessToken: result.AccessToken, SessionID: result.SessionID, User: identity.UserInfoFromDomain(result.User)})
}

func (handler *routeHandler) refresh(c *gin.Context) {
	if !handler.checkBrowser(c) {
		return
	}
	if !bindEmptySessionControl(c) {
		return
	}
	attempt := c.GetHeader("X-Refresh-Attempt-ID")
	if len(c.Request.Header.Values("X-Refresh-Attempt-ID")) != 1 || !application.ValidSessionIdentifier(attempt) {
		identityRequestError(c, nil)
		return
	}
	token, _ := c.Cookie(refreshCookieName)
	pair, err := handler.service.Refresh(c.Request.Context(), application.RefreshRequest{RefreshToken: token, AttemptID: attempt})
	if err != nil {
		if code, _ := application.CodeOf(err); code == application.CodeRefreshTokenInvalid {
			handler.setRefreshCookie(c, "", true)
		}
		writeIdentityError(c, err)
		return
	}
	handler.setRefreshCookie(c, pair.RefreshToken, false)
	identitySuccess(c, identity.RefreshResponse{AccessToken: pair.AccessToken, SessionID: pair.SessionID})
}

func (handler *routeHandler) logout(c *gin.Context) {
	if !handler.checkBrowser(c) {
		return
	}
	if !bindEmptySessionControl(c) {
		return
	}
	token, _ := c.Cookie(refreshCookieName)
	if err := handler.service.Logout(c.Request.Context(), token); err != nil {
		writeIdentityError(c, err)
		return
	}
	handler.setRefreshCookie(c, "", true)
	identitySuccess(c, nil)
}
func (handler *routeHandler) getInfo(c *gin.Context) {
	user, err := handler.users.Get(c.Request.Context(), c.GetUint("userID"))
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, identity.UserInfoFromDomain(user))
}

func (handler *routeHandler) avatarUploadPolicy(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if handler.avatarMaxBytes <= 0 {
		writeIdentityError(c, application.NewError(application.CodeInternalError, nil))
		return
	}
	identitySuccess(c, identity.AvatarUploadPolicy{MaxBytes: handler.avatarMaxBytes})
}

func (handler *routeHandler) updateSelf(c *gin.Context) {
	var request identity.UpdateSelfRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	user, err := handler.users.UpdateSelf(c.Request.Context(), c.GetUint("userID"), application.UpdateSelfRequest{Nickname: request.Nickname, Email: request.Email, CurrentPassword: request.CurrentPassword, AvatarPresent: request.HasAvatarField()})
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, identity.UserInfoFromDomain(user))
}

func (handler *routeHandler) changePassword(c *gin.Context) {
	var request identity.ChangePasswordRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	err := handler.users.ChangePassword(c.Request.Context(), c.GetUint("userID"), application.ChangePasswordRequest{OldPassword: request.OldPassword, NewPassword: request.NewPassword, ConfirmPassword: request.ConfirmPassword})
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, nil)
}

func (handler *routeHandler) resendEmailVerification(c *gin.Context) {
	if handler.emailVerification == nil {
		writeIdentityError(c, application.NewError(application.CodeInternalError, nil))
		return
	}
	if err := handler.emailVerification.Resend(c.Request.Context(), c.GetUint("userID")); err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, nil)
}

func (handler *routeHandler) confirmEmailVerification(c *gin.Context) {
	if handler.emailVerification == nil {
		writeIdentityError(c, application.NewError(application.CodeInternalError, nil))
		return
	}
	var request identity.EmailVerificationRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	if err := handler.emailVerification.Confirm(c.Request.Context(), c.GetUint("userID"), request.Token); err != nil {
		writeIdentityError(c, err)
		return
	}
	user, err := handler.users.Get(c.Request.Context(), c.GetUint("userID"))
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, identity.UserInfoFromDomain(user))
}

func (handler *routeHandler) emailVerificationPolicy(c *gin.Context) {
	enabled := handler.emailVerification != nil && handler.emailVerification.Enabled()
	identitySuccess(c, identity.EmailVerificationPolicy{Enabled: enabled})
}

func (handler *routeHandler) cancelEmailVerification(c *gin.Context) {
	if handler.emailVerification == nil {
		writeIdentityError(c, application.NewError(application.CodeInternalError, nil))
		return
	}
	var request identity.CancelEmailVerificationRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	if err := handler.emailVerification.Cancel(c.Request.Context(), c.GetUint("userID"), request.PendingEmail); err != nil {
		writeIdentityError(c, err)
		return
	}
	user, err := handler.users.Get(c.Request.Context(), c.GetUint("userID"))
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, identity.UserInfoFromDomain(user))
}

func (handler *routeHandler) createUser(c *gin.Context) {
	var request identity.AdminCreateUserRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	user, err := handler.users.CreateByAdmin(c.Request.Context(), c.GetUint("userID"), application.AdminCreateUserRequest{
		Username: request.Username,
		Password: request.Password,
		Email:    request.Email,
		Nickname: request.Nickname,
		Status:   request.Status,
	})
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, user)
}

func (handler *routeHandler) updateUser(c *gin.Context) {
	targetID, ok := parseTargetID(c)
	if !ok {
		return
	}
	var request identity.AdminUpdateUserRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	user, err := handler.users.UpdateByAdmin(c.Request.Context(), c.GetUint("userID"), targetID, application.AdminUpdateUserRequest{Nickname: request.Nickname, Email: request.Email, Role: request.Role, Status: request.Status})
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, identity.UserInfoFromDomain(user))
}

func (handler *routeHandler) deleteUser(c *gin.Context) {
	targetID, ok := parseTargetID(c)
	if !ok {
		return
	}
	if err := handler.users.Delete(c.Request.Context(), c.GetUint("userID"), targetID); err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, nil)
}

func (handler *routeHandler) restoreUser(c *gin.Context) {
	targetID, ok := parseTargetID(c)
	if !ok {
		return
	}
	user, err := handler.users.Restore(c.Request.Context(), c.GetUint("userID"), targetID)
	if err != nil {
		writeAdminUserError(c, err)
		return
	}
	identitySuccess(c, user)
}

func (handler *routeHandler) anonymizeUser(c *gin.Context) {
	targetID, ok := parseTargetID(c)
	if !ok {
		return
	}
	var request identity.AdminAnonymizeUserRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		identityRequestError(c, err)
		return
	}
	if err := handler.users.Anonymize(c.Request.Context(), c.GetUint("userID"), targetID, request.ConfirmUsername); err != nil {
		writeAdminUserError(c, err)
		return
	}
	identitySuccess(c, nil)
}

func (handler *routeHandler) toggleStatus(c *gin.Context) {
	targetID, ok := parseTargetID(c)
	if !ok {
		return
	}
	status, err := handler.users.ToggleStatus(c.Request.Context(), c.GetUint("userID"), targetID)
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, map[string]int{"status": status})
}

func (handler *routeHandler) kickUser(c *gin.Context) {
	targetID, ok := parseTargetID(c)
	if !ok {
		return
	}
	if err := handler.users.Kick(c.Request.Context(), c.GetUint("userID"), targetID); err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, nil)
}

func parseTargetID(c *gin.Context) (uint, bool) {
	targetID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || targetID == 0 {
		identityRequestError(c, err)
		return 0, false
	}
	return uint(targetID), true
}

func badRequest(c *gin.Context, err error) {
	identityRequestError(c, err)
}

func (handler *routeHandler) initialContext(c *gin.Context) {
	result, err := handler.context.Load(c.Request.Context(), c.GetUint("userID"))
	if err != nil {
		writeIdentityError(c, err)
		return
	}
	identitySuccess(c, identity.InitialContextResponse{User: identity.UserInfoFromDomain(result.User), Roles: result.Roles, Permissions: result.Permissions, Menus: identity.MenuDetailsFromDomain(result.Menus)})
}

const avatarMultipartOverheadBytes = int64(256 * 1024)
const uploadMultipartMemoryBytes = int64(1 * 1024 * 1024)

func (handler *routeHandler) uploadAvatar(c *gin.Context) {
	file, cleanup, err := parseAvatarUpload(c, handler.avatarMaxBytes)
	defer cleanup()
	if err != nil {
		writeAvatarError(c, err)
		return
	}
	reader, err := file.Open()
	if err != nil {
		writeAvatarError(c, application.NewAvatarError("UPLOAD_BODY_INVALID", err))
		return
	}
	defer reader.Close()
	if handler.avatars == nil {
		writeAvatarError(c, application.NewAvatarError(application.AvatarCodeInternalError, nil))
		return
	}
	result, err := handler.avatars.Upload(c.Request.Context(), application.UploadAvatarInput{UserID: c.GetUint("userID"), FileName: file.Filename, ContentType: file.Header.Get("Content-Type"), Size: file.Size, MaxBytes: handler.avatarMaxBytes, Reader: reader})
	if err != nil {
		writeAvatarError(c, err)
		return
	}
	identitySuccess(c, identity.UserInfoFromDomain(result.User))
}

func (handler *routeHandler) restoreDefaultAvatar(c *gin.Context) {
	if handler.avatars == nil {
		writeAvatarError(c, application.NewAvatarError(application.AvatarCodeInternalError, nil))
		return
	}
	user, err := handler.avatars.RestoreDefault(c.Request.Context(), c.GetUint("userID"))
	if err != nil {
		writeAvatarError(c, err)
		return
	}
	identitySuccess(c, identity.UserInfoFromDomain(user))
}

func (handler *routeHandler) getAvatar(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 64)
	if err != nil || userID == 0 || handler.avatars == nil {
		writeAvatarContent(c, application.DefaultAvatarContent(), "public, max-age=300")
		return
	}
	writeAvatarContent(c, handler.avatars.Open(c.Request.Context(), uint(userID)), "public, max-age=300")
}

func (handler *routeHandler) getDefaultAvatar(c *gin.Context) {
	writeAvatarContent(c, application.DefaultAvatarContent(), "public, max-age=86400")
}

func writeAvatarContent(c *gin.Context, content application.AvatarContent, cacheControl string) {
	if content.Reader == nil || (content.ContentType != "image/jpeg" && content.ContentType != "image/png") {
		if content.Reader != nil {
			_ = content.Reader.Close()
		}
		content = application.DefaultAvatarContent()
	}
	defer content.Reader.Close()
	c.Header("Content-Type", content.ContentType)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", cacheControl)
	c.Status(http.StatusOK)
	if _, err := io.Copy(c.Writer, content.Reader); err != nil {
		_ = c.Error(err)
	}
}

func parseAvatarUpload(c *gin.Context, maxFileBytes int64) (*multipart.FileHeader, func(), error) {
	if maxFileBytes <= 0 {
		maxFileBytes = 5 * 1024 * 1024
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxFileBytes+avatarMultipartOverheadBytes)
	if err := c.Request.ParseMultipartForm(uploadMultipartMemoryBytes); err != nil {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			return nil, func() {}, application.NewAvatarError("UPLOAD_BODY_TOO_LARGE", err)
		}
		return nil, func() {}, application.NewAvatarError("UPLOAD_BODY_INVALID", err)
	}
	form := c.Request.MultipartForm
	cleanup := func() {
		if form != nil {
			_ = form.RemoveAll()
		}
	}
	total := 0
	for _, files := range form.File {
		total += len(files)
	}
	if total == 0 {
		return nil, cleanup, application.NewAvatarError("UPLOAD_FILE_MISSING", nil)
	}
	files := form.File["file"]
	if total != 1 || len(files) != 1 {
		return nil, cleanup, application.NewAvatarError("UPLOAD_MULTIPLE_FILES", nil)
	}
	if files[0].Size == 0 {
		return nil, cleanup, application.NewAvatarError("FILE_EMPTY", nil)
	}
	if files[0].Size > maxFileBytes {
		return nil, cleanup, application.NewAvatarError("FILE_TOO_LARGE", nil)
	}
	return files[0], cleanup, nil
}

func writeAvatarError(c *gin.Context, err error) {
	code, ok := application.AvatarErrorCode(err)
	if !ok {
		code = application.AvatarCodeInternalError
	}
	definition := avatarDefinition(code, err)
	httpresponse.WriteError(c, definition, err, nil)
}
