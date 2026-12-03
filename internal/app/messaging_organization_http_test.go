package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"admin/internal/app"
	authgorm "admin/internal/authorization/adapters/gorm"
	authdomain "admin/internal/authorization/domain"
	"admin/internal/files"
	"admin/internal/identity"
	messaginggorm "admin/internal/messaging/adapters/gorm"
	messagingdomain "admin/internal/messaging/domain"
	"admin/internal/organization"
	platformconfig "admin/internal/platform/config"
	"admin/internal/routecatalog"
	"admin/testsupport/testutil"

	"github.com/gin-gonic/gin"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestMessagingAppHTTPResolvesSystemWideOrganizationScope(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	redisClient := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	minioClient, err := minio.New("127.0.0.1:9000", &minio.Options{Creds: credentials.NewStaticV4("test", "test", ""), Secure: false})
	if err != nil {
		t.Fatalf("create MinIO client: %v", err)
	}

	application, err := app.New(context.Background(), testAppConfig(), app.Resources{
		DB: db, Redis: redisClient, MinIO: minioClient, Logger: zap.NewNop(),
	}, app.Options{
		Seed: func(context.Context, platformconfig.Config, []routecatalog.Descriptor) error { return nil },
		Middleware: app.HTTPMiddleware{
			Authenticated: func(c *gin.Context) {
				c.Set("userID", uint(1))
				c.Next()
			},
			PermissionControlled: func(c *gin.Context) { c.Next() },
		},
	})
	if err != nil {
		t.Fatalf("assemble App: %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })

	seedMessagingSystemWideFixture(t, db)
	handler := application.Handler()

	requestJSON := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	listCategories := requestJSON(http.MethodGet, "/api/admin/message-categories?page=1&size=20", "")
	if listCategories.Code != http.StatusOK {
		t.Fatalf("system-wide category list status=%d body=%s", listCategories.Code, listCategories.Body.String())
	}

	removedRoutes := []struct {
		method, path string
	}{
		{http.MethodPost, "/api/user/messages/private"},
		{http.MethodDelete, "/api/user/messages/1/inbox"},
		{http.MethodPost, "/api/user/messages/1/revoke"},
		{http.MethodPost, "/api/user/messages/images"},
		{http.MethodGet, "/api/admin/messages"},
		{http.MethodPost, "/api/admin/messages/broadcast"},
		{http.MethodPost, "/api/admin/messages/1/revoke"},
	}
	for _, removed := range removedRoutes {
		resp := requestJSON(removed.method, removed.path, "")
		if resp.Code != http.StatusNotFound && resp.Code != http.StatusMethodNotAllowed {
			t.Fatalf("removed route %s %s status=%d body=%s, want 404 or 405", removed.method, removed.path, resp.Code, resp.Body.String())
		}
	}
	for _, descriptor := range application.Catalog().Snapshot() {
		if descriptor.DefaultPermissionCode == "admin.messages.broadcast.manage" {
			t.Fatalf("Route Catalog still exposes removed permission code on %s %s", descriptor.Method, descriptor.Path)
		}
	}
	announcement := requestJSON(http.MethodPost, "/api/admin/announcements", `{"category_code":"notice","title":"System notice","markdown":"Announcement body","all_users":true}`)
	if announcement.Code != http.StatusOK {
		t.Fatalf("system-wide announcement status=%d body=%s", announcement.Code, announcement.Body.String())
	}
	var announcementPayload struct {
		Data []struct {
			ID uint `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(announcement.Body.Bytes(), &announcementPayload); err != nil || len(announcementPayload.Data) != 2 || announcementPayload.Data[0].ID == 0 {
		t.Fatalf("system-wide announcement payload=%s err=%v", announcement.Body.String(), err)
	}

	published := requestJSON(http.MethodPost, "/api/admin/announcements/"+strconv.FormatUint(uint64(announcementPayload.Data[0].ID), 10)+"/publish", "")
	if published.Code != http.StatusOK {
		t.Fatalf("system-wide announcement publish status=%d body=%s", published.Code, published.Body.String())
	}
}

func seedMessagingSystemWideFixture(t *testing.T, db *gorm.DB) {
	t.Helper()
	user := identity.User{Model: gorm.Model{ID: 1}, Username: "messaging-admin", Password: "unused", Email: "messaging-admin@test.local", Status: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create messaging admin: %v", err)
	}
	role := authgorm.Role{Name: "Messaging all", Code: "messaging-all", Status: 1, DataScope: string(authdomain.DataScopeAll)}
	if err := db.Create(&role).Error; err != nil {
		t.Fatalf("create messaging role: %v", err)
	}
	if err := db.Create(&authgorm.UserRole{UserID: user.ID, RoleID: role.ID}).Error; err != nil {
		t.Fatalf("assign messaging role: %v", err)
	}
	for _, code := range []string{
		"admin.messages.category.manage",
		"admin.messages.announcement.manage",
	} {
		permission := authgorm.Permission{Name: code, Code: code, Group: "messaging"}
		if err := db.Create(&permission).Error; err != nil {
			t.Fatalf("create permission %q: %v", code, err)
		}
		if err := db.Create(&authgorm.RolePermission{RoleID: role.ID, PermissionID: permission.ID}).Error; err != nil {
			t.Fatalf("assign permission %q: %v", code, err)
		}
	}
	organizations := []organization.Unit{
		{Name: "Headquarters", Code: "hq", Status: 1},
		{Name: "Branch", Code: "branch", Status: 1},
	}
	if err := db.Create(&organizations).Error; err != nil {
		t.Fatalf("create organizations: %v", err)
	}
	categories := []messaginggorm.MessageCategory{
		{OrganizationID: organizations[0].ID, Code: "notice", Name: "Notice", Enabled: true},
		{OrganizationID: organizations[1].ID, Code: "notice", Name: "Notice", Enabled: true},
	}
	if err := db.Create(&categories).Error; err != nil {
		t.Fatalf("create message categories: %v", err)
	}
}

func TestMessagingAppHTTPUserInboxMetadataAndCategoriesWithoutAdminPermissions(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	redisClient := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	minioClient, err := minio.New("127.0.0.1:9000", &minio.Options{Creds: credentials.NewStaticV4("test", "test", ""), Secure: false})
	if err != nil {
		t.Fatalf("create MinIO client: %v", err)
	}

	ordinaryUserID := uint(200)
	application, err := app.New(context.Background(), testAppConfig(), app.Resources{
		DB: db, Redis: redisClient, MinIO: minioClient, Logger: zap.NewNop(),
	}, app.Options{
		Seed: func(context.Context, platformconfig.Config, []routecatalog.Descriptor) error { return nil },
		Middleware: app.HTTPMiddleware{
			Authenticated: func(c *gin.Context) {
				c.Set("userID", ordinaryUserID)
				c.Next()
			},
			PermissionControlled: func(c *gin.Context) { c.Next() },
		},
	})
	if err != nil {
		t.Fatalf("assemble App: %v", err)
	}
	t.Cleanup(func() { _ = application.Close() })

	user := identity.User{Model: gorm.Model{ID: ordinaryUserID}, Username: "plain-member", Password: "unused", Email: "plain@test.local", Status: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	orgs := []organization.Unit{
		{Name: "总部", Code: "hq-user", Status: 1},
		{Name: "华东分部", Code: "east-user", Status: 1},
		{Name: "外部组织", Code: "outside-user", Status: 1},
	}
	if err := db.Create(&orgs).Error; err != nil {
		t.Fatalf("create orgs: %v", err)
	}
	if err := db.Create(&[]organization.Membership{
		{UserID: ordinaryUserID, OrganizationID: orgs[0].ID},
		{UserID: ordinaryUserID, OrganizationID: orgs[1].ID},
	}).Error; err != nil {
		t.Fatalf("create memberships: %v", err)
	}
	cats := []messaginggorm.MessageCategory{
		{OrganizationID: orgs[0].ID, Code: "ops", Name: "运维公告", Sort: 1, Enabled: true},
		{OrganizationID: orgs[0].ID, Code: "legacy-used", Name: "历史通告", Sort: 2, Enabled: false},
		{OrganizationID: orgs[0].ID, Code: "legacy-unused", Name: "未用停用", Sort: 3, Enabled: false},
		{OrganizationID: orgs[1].ID, Code: "ops", Name: "运维公告", Sort: 1, Enabled: true},
		{OrganizationID: orgs[2].ID, Code: "secret", Name: "外部公告", Sort: 1, Enabled: true},
	}
	if err := db.Create(&cats).Error; err != nil {
		t.Fatalf("create categories: %v", err)
	}
	if err := db.Model(&messaginggorm.MessageCategory{}).Where("id IN ?", []uint{cats[1].ID, cats[2].ID}).Update("enabled", false).Error; err != nil {
		t.Fatalf("disable legacy categories: %v", err)
	}

	publishedMsg := messaginggorm.Message{
		LogicalID: "11111111-1111-1111-1111-111111111111", OrganizationID: orgs[0].ID, SenderID: 1, CategoryID: cats[1].ID,
		Kind: messagingdomain.MessageKindAnnouncement, Status: messagingdomain.MessageStatusPublished,
		Title: "发布公告", BodyHTML: "<p>正文内容</p>", AggregateVersion: 1,
	}
	revokedMsg := messaginggorm.Message{
		LogicalID: "22222222-2222-2222-2222-222222222222", OrganizationID: orgs[1].ID, SenderID: 1, CategoryID: cats[3].ID,
		Kind: messagingdomain.MessageKindAnnouncement, Status: messagingdomain.MessageStatusRevoked,
		Title: "已撤销公告", BodyHTML: "<p>不可见正文</p>", AggregateVersion: 2,
	}
	if err := db.Create(&publishedMsg).Error; err != nil {
		t.Fatalf("create published message: %v", err)
	}
	if err := db.Create(&revokedMsg).Error; err != nil {
		t.Fatalf("create revoked message: %v", err)
	}
	if err := db.Create(&[]messaginggorm.MessageAudience{
		{MessageID: publishedMsg.ID, OrganizationID: orgs[0].ID, Type: messagingdomain.AudienceTypeOrganization},
		{MessageID: revokedMsg.ID, OrganizationID: orgs[1].ID, Type: messagingdomain.AudienceTypeOrganization},
	}).Error; err != nil {
		t.Fatalf("create audiences: %v", err)
	}
	img1 := files.File{Name: "1.png", Bucket: "files", ObjectName: "message-images/1.png", ContentType: "image/png", Purpose: "message_image", LogicalMessageID: publishedMsg.LogicalID, ValidationStatus: files.FileValidationStatusValidated}
	img2 := files.File{Name: "2.jpg", Bucket: "files", ObjectName: "message-images/2.jpg", ContentType: "image/jpeg", Purpose: "message_image", LogicalMessageID: publishedMsg.LogicalID, ValidationStatus: files.FileValidationStatusValidated}
	imgRevoked := files.File{Name: "r.png", Bucket: "files", ObjectName: "message-images/r.png", ContentType: "image/png", Purpose: "message_image", LogicalMessageID: revokedMsg.LogicalID, ValidationStatus: files.FileValidationStatusValidated}
	for _, file := range []*files.File{&img1, &img2, &imgRevoked} {
		if err := db.Create(file).Error; err != nil {
			t.Fatalf("create file: %v", err)
		}
	}

	handler := application.Handler()
	getJSON := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}

	catResp := getJSON("/api/user/messages/categories")
	if catResp.Code != http.StatusOK {
		t.Fatalf("GET /api/user/messages/categories status=%d body=%s", catResp.Code, catResp.Body.String())
	}
	var catPayload struct {
		Data struct {
			Items []struct {
				ID               uint   `json:"id"`
				OrganizationID   uint   `json:"organization_id"`
				OrganizationName string `json:"organization_name"`
				Name             string `json:"name"`
				Enabled          bool   `json:"enabled"`
			} `json:"items"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(catResp.Body.Bytes(), &catPayload); err != nil {
		t.Fatalf("decode categories: %v", err)
	}
	if catPayload.Data.Total != 3 || len(catPayload.Data.Items) != 3 {
		t.Fatalf("categories = %#v, want 3 (2 enabled + 1 disabled-in-window)", catPayload.Data)
	}
	if catPayload.Data.Items[0].ID != cats[0].ID || catPayload.Data.Items[0].OrganizationName != "总部" ||
		catPayload.Data.Items[1].ID != cats[1].ID || catPayload.Data.Items[1].Enabled || catPayload.Data.Items[1].OrganizationName != "总部" ||
		catPayload.Data.Items[2].ID != cats[3].ID || catPayload.Data.Items[2].OrganizationName != "华东分部" {
		t.Fatalf("unexpected category order/metadata: %#v", catPayload.Data.Items)
	}

	inboxResp := getJSON("/api/user/messages?page=1&size=20")
	if inboxResp.Code != http.StatusOK {
		t.Fatalf("GET /api/user/messages status=%d body=%s", inboxResp.Code, inboxResp.Body.String())
	}
	var inboxPayload struct {
		Data struct {
			Items []struct {
				ID               uint   `json:"id"`
				Status           string `json:"status"`
				CategoryName     string `json:"category_name"`
				OrganizationName string `json:"organization_name"`
				BodyHTML         string `json:"body_html"`
				ImageIDs         []uint `json:"image_ids"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(inboxResp.Body.Bytes(), &inboxPayload); err != nil || len(inboxPayload.Data.Items) != 2 {
		t.Fatalf("decode inbox: body=%s err=%v", inboxResp.Body.String(), err)
	}
	byID := make(map[uint]int, len(inboxPayload.Data.Items))
	for index, item := range inboxPayload.Data.Items {
		byID[item.ID] = index
	}
	pub := inboxPayload.Data.Items[byID[publishedMsg.ID]]
	if pub.CategoryName != "历史通告" || pub.OrganizationName != "总部" || len(pub.ImageIDs) != 2 || pub.ImageIDs[0] != img1.ID || pub.ImageIDs[1] != img2.ID {
		t.Fatalf("published inbox item = %#v", pub)
	}
	rev := inboxPayload.Data.Items[byID[revokedMsg.ID]]
	if rev.CategoryName != "运维公告" || rev.OrganizationName != "华东分部" || rev.BodyHTML != "" || len(rev.ImageIDs) != 0 {
		t.Fatalf("revoked inbox item = %#v", rev)
	}

	detailResp := getJSON("/api/user/messages/" + strconv.FormatUint(uint64(publishedMsg.ID), 10))
	if detailResp.Code != http.StatusOK {
		t.Fatalf("GET /api/user/messages/:id status=%d body=%s", detailResp.Code, detailResp.Body.String())
	}
	var detailPayload struct {
		Data struct {
			CategoryName     string `json:"category_name"`
			OrganizationName string `json:"organization_name"`
			ImageIDs         []uint `json:"image_ids"`
		} `json:"data"`
	}
	if err := json.Unmarshal(detailResp.Body.Bytes(), &detailPayload); err != nil || detailPayload.Data.CategoryName != "历史通告" || detailPayload.Data.OrganizationName != "总部" || len(detailPayload.Data.ImageIDs) != 2 {
		t.Fatalf("detail payload = %#v body=%s err=%v", detailPayload.Data, detailResp.Body.String(), err)
	}
}
