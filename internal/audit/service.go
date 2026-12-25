package audit

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const (
	AuditCategoryAPI        = "api"
	AuditCategoryLogin      = "login"
	AuditCategoryOperation  = "operation"
	AuditCategoryPermission = "permission"
	AuditCategoryDataAccess = "data_access"
	AuditCategoryMessage    = "message"

	UploadValidationAccepted = "accepted"
	UploadValidationRejected = "rejected"
	MaxAuditBodySize         = 2000
	MaxAuditPageSize         = 50

	auditTimeLayout = "2006-01-02 15:04:05"
)

// UploadAuditMetadata is the allowlist persisted for upload operations. It
// excludes bytes, local paths, object names, URLs, credentials and errors.
type UploadAuditMetadata struct {
	Purpose          string `json:"purpose"`
	FileName         string `json:"file_name,omitempty"`
	FileSize         int64  `json:"file_size,omitempty"`
	DeclaredMIME     string `json:"declared_mime,omitempty"`
	DetectedMIME     string `json:"detected_mime,omitempty"`
	ValidationResult string `json:"validation_result"`
	ReasonCode       string `json:"reason_code,omitempty"`
	PolicyVersion    string `json:"policy_version,omitempty"`
}

func UploadMetadata(value any) json.RawMessage {
	if value == nil {
		return nil
	}
	kind := reflect.TypeOf(value).Kind()
	if kind == reflect.Pointer {
		if reflect.ValueOf(value).IsNil() {
			return nil
		}
		kind = reflect.TypeOf(value).Elem().Kind()
	}
	// Metadata must come from a typed caller-owned struct. Maps are rejected
	// so arbitrary Gin context values cannot smuggle fields into the log.
	if kind != reflect.Struct {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var metadata UploadAuditMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return nil
	}
	if metadata.Purpose == "" && metadata.ValidationResult == "" {
		return nil
	}
	data, err = json.Marshal(metadata)
	if err != nil {
		return nil
	}
	return json.RawMessage(data)
}

var sensitiveAuditFields = map[string]struct{}{
	"password": {}, "old_password": {}, "new_password": {}, "confirm_password": {}, "current_password": {},
	"captcha_code": {}, "access_token": {}, "refresh_token": {}, "token": {}, "authorization": {},
	"cookie": {}, "set-cookie": {}, "set_cookie": {}, "setcookie": {},
	"accesstoken": {}, "refreshtoken": {}, "refresh_id": {}, "refreshid": {}, "jti": {}, "jwt": {},
	"material": {}, "tokenissue": {}, "token_issue": {}, "signing_material": {}, "token_material": {},
	"email": {}, "pending_email": {},
	"markdown": {}, "body": {}, "body_html": {}, "html": {}, "content": {},
	"external_url": {}, "image_url": {}, "redirect_url": {}, "url": {},
}

func SanitizeBody(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if string(body) == "[multipart omitted]" {
		return string(body)
	}
	var data any
	if err := json.Unmarshal(body, &data); err != nil {
		return ""
	}
	switch data.(type) {
	case map[string]any, []any:
		maskSensitiveValue(data)
	default:
		return ""
	}
	sanitized, err := json.Marshal(data)
	if err != nil {
		return ""
	}
	return TruncateBody(string(sanitized))
}

func SanitizeBodyForPath(method, path string, body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if string(body) == "[multipart omitted]" {
		return string(body)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method != "GET" && method != "HEAD" && isMessageAuditPath(path) {
		return "[message omitted]"
	}
	return SanitizeBody(body)
}

func isMessageAuditPath(path string) bool {
	normalized := strings.ToLower(strings.TrimSpace(path))
	if normalized != "/" {
		normalized = strings.TrimRight(normalized, "/")
	}
	return strings.HasPrefix(normalized, "/api/user/messages") ||
		strings.HasPrefix(normalized, "/api/admin/messages") ||
		strings.HasPrefix(normalized, "/api/admin/announcements") ||
		strings.HasPrefix(normalized, "/api/admin/message-categories")
}

var auditQueryAllowlist = map[string]struct{}{
	"page": {}, "size": {}, "user_id": {}, "username": {}, "method": {}, "path": {},
	"status": {}, "category": {}, "start_time": {}, "end_time": {},
}

func SanitizeQuery(rawQuery string) string {
	if strings.TrimSpace(rawQuery) == "" {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return ""
	}
	for key := range values {
		if _, allowed := auditQueryAllowlist[key]; !allowed {
			delete(values, key)
		}
	}
	return values.Encode()
}

func TruncateBody(body string) string {
	if len(body) <= MaxAuditBodySize {
		return body
	}
	return body[:MaxAuditBodySize] + "..."
}

func MaskSensitiveFields(data map[string]any) {
	maskSensitiveValue(data)
}

func maskSensitiveValue(value any) {
	switch current := value.(type) {
	case map[string]any:
		for key, nested := range current {
			if _, ok := sensitiveAuditFields[strings.ToLower(key)]; ok {
				current[key] = "***"
				continue
			}
			maskSensitiveValue(nested)
		}
	case []any:
		for _, nested := range current {
			maskSensitiveValue(nested)
		}
	}
}

func Classify(method, path string) string {
	method = strings.ToUpper(strings.TrimSpace(method))
	normalized := strings.ToLower(strings.TrimSpace(path))
	if normalized != "/" {
		normalized = strings.TrimRight(normalized, "/")
	}
	if strings.HasPrefix(normalized, "/api/user/messages") || strings.HasPrefix(normalized, "/api/admin/messages") || strings.HasPrefix(normalized, "/api/admin/announcements") || strings.HasPrefix(normalized, "/api/admin/message-categories") {
		return AuditCategoryMessage
	}
	if normalized == "/api/login" {
		return AuditCategoryLogin
	}
	if method == "GET" {
		return AuditCategoryDataAccess
	}
	if method == "POST" || method == "PUT" || method == "PATCH" || method == "DELETE" {
		if strings.HasPrefix(normalized, "/api/admin/permissions") || strings.HasPrefix(normalized, "/api/admin/permission-groups") || strings.HasPrefix(normalized, "/api/admin/menus") || strings.HasPrefix(normalized, "/api/admin/apis") {
			return AuditCategoryPermission
		}
		if strings.HasPrefix(normalized, "/api/admin/roles/") && (strings.HasSuffix(normalized, "/permissions") || strings.HasSuffix(normalized, "/menus")) {
			return AuditCategoryPermission
		}
		if strings.HasPrefix(normalized, "/api/admin/users/") && strings.HasSuffix(normalized, "/role-bindings") {
			return AuditCategoryPermission
		}
		return AuditCategoryOperation
	}
	return AuditCategoryAPI
}
func MessageMetadata(method, path string) json.RawMessage {
	method = strings.ToUpper(strings.TrimSpace(method))
	path = strings.TrimRight(strings.TrimSpace(path), "/")
	if !strings.HasPrefix(path, "/api/user/messages") && !strings.HasPrefix(path, "/api/admin/messages") && !strings.HasPrefix(path, "/api/admin/announcements") && !strings.HasPrefix(path, "/api/admin/message-categories") {
		return nil
	}
	action := "message.operation"
	switch {
	case method == "POST" && path == "/api/user/messages/private":
		action = "message.send"
	case method == "POST" && strings.HasSuffix(path, "/ws-ticket"):
		action = "websocket.ticket"
	case method == "GET" && strings.HasSuffix(path, "/ws"):
		action = "websocket.upgrade"
	case method == "PUT" && strings.HasSuffix(path, "/read"):
		action = "message.read"
	case method == "DELETE" && strings.HasSuffix(path, "/inbox"):
		action = "message.inbox.delete"
	case method == "POST" && strings.HasSuffix(path, "/revoke"):
		action = "message.revoke"
	case method == "POST" && path == "/api/admin/announcements":
		action = "announcement.create"
	case method == "PUT" && strings.HasPrefix(path, "/api/admin/announcements/"):
		action = "announcement.edit"
	case method == "POST" && strings.HasSuffix(path, "/publish"):
		action = "announcement.publish"
	case method == "POST" && path == "/api/admin/messages/broadcast":
		action = "broadcast.create"
	case method == "POST" && strings.HasSuffix(path, "/images"):
		action = "message.image.upload"
	case strings.Contains(path, "/message-categories"):
		action = "category.change"
	}
	metadata := struct {
		Action     string `json:"action"`
		ResourceID uint   `json:"resource_id,omitempty"`
	}{Action: action, ResourceID: messageResourceID(path)}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return nil
	}
	return encoded
}

func messageResourceID(path string) uint {
	parts := strings.Split(path, "/")
	for index := len(parts) - 1; index >= 0; index-- {
		if id, err := strconv.ParseUint(parts[index], 10, 0); err == nil && id > 0 {
			return uint(id)
		}
	}
	return 0
}

// Worker is the queue consumer seam used by process composition.
type Worker interface {
	Record(context.Context, AuditLog)
}

var _ Worker = (*RecorderWorker)(nil)

type QueryService struct{ repository QueryRepository }

func NewQueryService(repository QueryRepository) *QueryService {
	return &QueryService{repository: repository}
}

func (service *QueryService) List(ctx context.Context, request AuditLogListRequest) ([]AuditLogInfo, int64, error) {
	return service.list(ctx, request, nil)
}
func (service *QueryService) ListByCategories(ctx context.Context, request AuditLogListRequest, categories ...string) ([]AuditLogInfo, int64, error) {
	return service.list(ctx, request, categories)
}
func (service *QueryService) list(ctx context.Context, request AuditLogListRequest, categories []string) ([]AuditLogInfo, int64, error) {
	request, err := NormalizeListRequest(request)
	if err != nil {
		return nil, 0, err
	}
	logs, total, err := service.repository.List(ctx, request, categories)
	if err != nil {
		return nil, 0, err
	}
	result := make([]AuditLogInfo, len(logs))
	for index, log := range logs {
		result[index] = ToInfo(log)
	}
	return result, total, nil
}

func NormalizePage(request AuditLogListRequest) AuditLogListRequest {
	if request.Page <= 0 {
		request.Page = 1
	}
	if request.Size <= 0 {
		request.Size = 10
	}
	if request.Size > MaxAuditPageSize {
		request.Size = MaxAuditPageSize
	}
	return request
}

// NormalizeListRequest validates the query time range in the same local
// location used by the recorder and MySQL DSN, then exposes parsed bounds to
// the persistence adapter.
func NormalizeListRequest(request AuditLogListRequest) (AuditLogListRequest, error) {
	request = NormalizePage(request)
	start, err := parseAuditTime(request.StartTime)
	if err != nil {
		return request, NewError(CodeValidationInvalid, err)
	}
	end, err := parseAuditTime(request.EndTime)
	if err != nil {
		return request, NewError(CodeValidationInvalid, err)
	}
	if !start.IsZero() && !end.IsZero() && start.After(end) {
		return request, NewError(CodeValidationInvalid, errors.New("start_time is after end_time"))
	}
	request.StartAt = start
	request.EndAt = end
	return request, nil
}

func parseAuditTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	return time.ParseInLocation(auditTimeLayout, value, time.Local)
}

func ToInfo(log AuditLog) AuditLogInfo {
	return AuditLogInfo{ID: log.ID, UserID: log.UserID, Username: log.Username, Method: log.Method, Path: log.Path,
		Query: log.Query, Body: log.Body, Metadata: log.Metadata, Status: log.Status, Duration: log.Duration,
		ClientIP: log.ClientIP, UserAgent: log.UserAgent, Category: log.Category, CreatedAt: log.CreatedAt.Format("2006-01-02 15:04:05")}
}

type RecorderWorker struct {
	repository RecorderRepository
	username   UsernameReader
	logger     Logger
	clock      Clock
}

func NewRecorderWorker(repository RecorderRepository, logger Logger, clock Clock, username ...UsernameReader) *RecorderWorker {
	if clock == nil {
		clock = systemClock{}
	}
	var reader UsernameReader
	if len(username) > 0 {
		reader = username[0]
	}
	return &RecorderWorker{repository: repository, username: reader, logger: logger, clock: clock}
}
func (worker *RecorderWorker) Record(ctx context.Context, log AuditLog) {
	if log.CreatedAt.IsZero() {
		log.CreatedAt = worker.clock.Now()
	}
	if worker.username != nil && log.UserID > 0 && log.Username == "" {
		if username, err := worker.username.Username(ctx, log.UserID); err == nil {
			log.Username = username
		}
	}
	if err := worker.repository.Create(ctx, &log); err != nil && worker.logger != nil {
		worker.logger.Error("create audit log failed", err)
	}
}

// AsyncRecorder delegates submission to a caller-owned queue and never blocks
// the request path on persistence.
type AsyncRecorder struct{ queue RecorderQueue }

func NewAsyncRecorder(queue RecorderQueue) *AsyncRecorder { return &AsyncRecorder{queue: queue} }
func (recorder *AsyncRecorder) Submit(log AuditLog) {
	if recorder != nil && recorder.queue != nil {
		recorder.queue.Submit(log)
	}
}

// ArchiveAuditLogs is the descriptive application-service spelling used by
// background job composition.
func (service *ArchiveService) ArchiveAuditLogs(ctx context.Context, options ArchiveOptions) error {
	return service.Archive(ctx, options)
}
