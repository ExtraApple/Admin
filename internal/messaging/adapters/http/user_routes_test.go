package httpadapter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
	"admin/internal/routecatalog"
	"github.com/gin-gonic/gin"
)

type userHandlerOrganizationFake struct{}

func (userHandlerOrganizationFake) Memberships(context.Context, uint) ([]application.OrganizationMembership, error) {
	return []application.OrganizationMembership{{OrganizationID: 10}}, nil
}
func (userHandlerOrganizationFake) DescendantOrganizationIDs(context.Context, []uint) ([]uint, error) {
	panic("unused")
}
func (userHandlerOrganizationFake) MemberUserIDs(context.Context, uint) ([]uint, error) {
	panic("unused")
}
func (userHandlerOrganizationFake) RoleMemberUserIDs(context.Context, uint, uint) ([]uint, error) {
	panic("unused")
}

type userHandlerInboxStoreFake struct {
	items     map[uint]application.InboxMessage
	query     application.InboxQuery
	readCalls int
}

func (store *userHandlerInboxStoreFake) ListInbox(_ context.Context, query application.InboxQuery) ([]application.InboxMessage, int64, error) {
	store.query = query
	items := make([]application.InboxMessage, 0, len(store.items))
	for _, item := range store.items {
		items = append(items, item)
	}
	return items, int64(len(items)), nil
}
func (store *userHandlerInboxStoreFake) FindInboxMessage(_ context.Context, identity application.InboxIdentity) (application.InboxMessage, bool, error) {
	item, ok := store.items[identity.UserID]
	return item, ok, nil
}
func (store *userHandlerInboxStoreFake) MarkInboxRead(context.Context, application.InboxIdentity, time.Time) (bool, error) {
	store.readCalls++
	return true, nil
}
func (*userHandlerInboxStoreFake) CountUnreadInbox(context.Context, application.InboxQuery) (application.UnreadInboxCount, error) {
	return application.UnreadInboxCount{Announcement: 1, Total: 1}, nil
}
func (*userHandlerInboxStoreFake) ListInboxCategoryIDs(context.Context, application.InboxQuery) ([]uint, error) {
	return nil, nil
}

type userHandlerFilesFake struct {
	upload  application.MessageImageUpload
	binding application.MessageImageBinding
	openErr error
}

func (files *userHandlerFilesFake) UploadMessageImage(_ context.Context, upload application.MessageImageUpload) (application.TemporaryMessageImage, error) {
	files.upload = upload
	return application.TemporaryMessageImage{ID: 9, ExpiresAt: time.Date(2026, 8, 24, 1, 15, 0, 0, time.UTC)}, nil
}
func (files *userHandlerFilesFake) BindMessageImages(_ context.Context, binding application.MessageImageBinding) error {
	files.binding = binding
	return nil
}
func (files *userHandlerFilesFake) OpenMessageImage(context.Context, application.VisibleMessageImage) (application.MessageImageContent, error) {
	if files.openErr != nil {
		return application.MessageImageContent{}, files.openErr
	}
	return application.MessageImageContent{Reader: io.NopCloser(strings.NewReader("img")), ContentType: "image/png", Size: 3}, nil
}

func TestUserMessageHandlerMapsInvalidQueryToFourFieldError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := application.NewService(application.Dependencies{Inbox: &userHandlerInboxStoreFake{}, Organizations: userHandlerOrganizationFake{}})
	descriptor := findMessageRoute(t, Routes(service), http.MethodGet, "/api/user/messages")
	context, response := newGinRequest(t, http.MethodGet, "/api/user/messages?page=0", "")
	context.Set("userID", uint(7))
	descriptor.Handler(context)
	var envelope map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || response.Code != http.StatusBadRequest || envelope["error_code"] != CodeRequestInvalid || envelope["code"] != float64(http.StatusBadRequest) || envelope["data"] != nil {
		t.Fatalf("invalid request response=%d body=%s envelope=%#v err=%v", response.Code, response.Body.String(), envelope, err)
	}
}

func TestUserMessageHandlerListsFiltersMarksReadAndCountsUnreadInbox(t *testing.T) {
	item := application.InboxMessage{Message: domain.Message{ID: 41, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, Title: "notice"}}
	inbox := &userHandlerInboxStoreFake{items: map[uint]application.InboxMessage{7: item}}
	service := application.NewService(application.Dependencies{Inbox: inbox, Organizations: userHandlerOrganizationFake{}, Clock: application.ClockFunc(time.Now)})
	list := findMessageRoute(t, Routes(service), http.MethodGet, "/api/user/messages")
	context, response := newGinRequest(t, http.MethodGet, "/api/user/messages?page=2&size=5&read=false&category_id=3&keyword=notice", "")
	context.Set("userID", uint(7))
	list.Handler(context)
	if response.Code != http.StatusOK || inbox.query.UserID != 7 || inbox.query.Offset != 5 || inbox.query.Limit != 5 || inbox.query.CategoryID != 3 || inbox.query.Keyword != "notice" || inbox.query.Read == nil || *inbox.query.Read {
		t.Fatalf("list response=%d query=%#v body=%s", response.Code, inbox.query, response.Body.String())
	}

	read := findMessageRoute(t, Routes(service), http.MethodPut, "/api/user/messages/:id/read")
	context, response = newGinRequest(t, http.MethodPut, "/api/user/messages/41/read", "")
	context.Params = gin.Params{{Key: "id", Value: "41"}}
	context.Set("userID", uint(7))
	read.Handler(context)
	if response.Code != http.StatusOK || inbox.readCalls != 1 {
		t.Fatalf("read response=%d calls=%d body=%s", response.Code, inbox.readCalls, response.Body.String())
	}

	unread := findMessageRoute(t, Routes(service), http.MethodGet, "/api/user/messages/unread-count")
	context, response = newGinRequest(t, http.MethodGet, "/api/user/messages/unread-count", "")
	context.Set("userID", uint(7))
	unread.Handler(context)
	var unreadEnvelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &unreadEnvelope); err != nil || response.Code != http.StatusOK || unreadEnvelope.Data["announcement"] != float64(1) || unreadEnvelope.Data["total"] != float64(1) {
		t.Fatalf("unread response=%d body=%s err=%v", response.Code, response.Body.String(), err)
	}
	if _, exists := unreadEnvelope.Data["private"]; exists {
		t.Fatalf("unread response must not include private: %s", response.Body.String())
	}
	if _, exists := unreadEnvelope.Data["broadcast"]; exists {
		t.Fatalf("unread response must not include broadcast: %s", response.Body.String())
	}
}

func TestUserMessageHandlerReadsVisibleImageThroughMessagingService(t *testing.T) {
	message := domain.Message{ID: 41, LogicalID: "logical-41", Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished}
	inbox := &userHandlerInboxStoreFake{items: map[uint]application.InboxMessage{7: {Message: message}}}
	files := &userHandlerFilesFake{}
	service := application.NewService(application.Dependencies{Inbox: inbox, Organizations: userHandlerOrganizationFake{}, Files: files})
	descriptor := findMessageRoute(t, Routes(service), http.MethodGet, "/api/user/messages/:id/images/:image_id")
	context, response := newGinRequest(t, http.MethodGet, "/api/user/messages/41/images/9", "")
	context.Params = gin.Params{{Key: "id", Value: "41"}, {Key: "image_id", Value: "9"}}
	context.Set("userID", uint(7))
	descriptor.Handler(context)
	if response.Code != http.StatusOK || response.Body.String() != "img" || response.Header().Get("Content-Type") != "image/png" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("image response=%d headers=%#v body=%q", response.Code, response.Header(), response.Body.String())
	}
}

func TestUserMessageHandlerMapsImageAccessErrorsToStableContracts(t *testing.T) {
	tests := []struct {
		name, errorCode string
		err             error
		status          int
	}{
		{name: "not found", errorCode: CodeNotFound, err: application.ErrNotFound, status: http.StatusNotFound},
		{name: "dependency", errorCode: CodeInternalError, err: application.ErrMessagingDependency, status: http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			message := domain.Message{ID: 41, LogicalID: "logical-41", Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished}
			inbox := &userHandlerInboxStoreFake{items: map[uint]application.InboxMessage{7: {Message: message}}}
			files := &userHandlerFilesFake{openErr: test.err}
			service := application.NewService(application.Dependencies{Inbox: inbox, Organizations: userHandlerOrganizationFake{}, Files: files})
			descriptor := findMessageRoute(t, Routes(service), http.MethodGet, "/api/user/messages/:id/images/:image_id")
			context, response := newGinRequest(t, http.MethodGet, "/api/user/messages/41/images/9", "")
			context.Params = gin.Params{{Key: "id", Value: "41"}, {Key: "image_id", Value: "9"}}
			context.Set("userID", uint(7))
			descriptor.Handler(context)
			if response.Code != test.status || !strings.Contains(response.Body.String(), `"error_code":"`+test.errorCode+`"`) {
				t.Fatalf("image error response=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}

type userHandlerNamedOrganizationFake struct {
	userHandlerOrganizationFake
}

func (userHandlerNamedOrganizationFake) OrganizationNames(context.Context, []uint) (map[uint]string, error) {
	return map[uint]string{10: "总部"}, nil
}

func TestUserMessageHandlerListsUserCategoriesWithOrganizationName(t *testing.T) {
	categories := &adminCategoryStoreFake{list: []domain.MessageCategory{{ID: 3, OrganizationID: 10, Code: "ops", Name: "运维公告", Sort: 1, Enabled: true}}}
	service := application.NewService(application.Dependencies{
		Inbox:         &userHandlerInboxStoreFake{},
		Categories:    categories,
		Organizations: userHandlerNamedOrganizationFake{},
	})
	descriptor := findMessageRoute(t, Routes(service), http.MethodGet, "/api/user/messages/categories")
	context, response := newGinRequest(t, http.MethodGet, "/api/user/messages/categories", "")
	context.Set("userID", uint(7))
	descriptor.Handler(context)
	var payload struct {
		Data CategoryListResponse `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || response.Code != http.StatusOK || payload.Data.Total != 1 || len(payload.Data.Items) != 1 || payload.Data.Items[0].OrganizationName != "总部" || payload.Data.Items[0].Name != "运维公告" {
		t.Fatalf("categories response=%d body=%s err=%v", response.Code, response.Body.String(), err)
	}
}

func findMessageRoute(t *testing.T, routes []routecatalog.Descriptor, method, path string) routecatalog.Descriptor {
	t.Helper()
	for _, route := range routes {
		if route.Method == method && route.Path == path {
			return route
		}
	}
	t.Fatalf("route %s %s not found", method, path)
	return routecatalog.Descriptor{}
}

func newGinRequest(t *testing.T, method, path, body string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = request
	return context, response
}
