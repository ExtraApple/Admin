package application_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	messaginggorm "admin/internal/messaging/adapters/gorm"
	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
	"admin/testsupport/testutil"
)

type visibleImageInboxFake struct {
	item     application.InboxMessage
	visible  bool
	identity application.InboxIdentity
}

func (store *visibleImageInboxFake) ListInbox(context.Context, application.InboxQuery) ([]application.InboxMessage, int64, error) {
	panic("unused")
}

func (store *visibleImageInboxFake) FindInboxMessage(_ context.Context, identity application.InboxIdentity) (application.InboxMessage, bool, error) {
	store.identity = identity
	return store.item, store.visible, nil
}

func (store *visibleImageInboxFake) MarkInboxRead(context.Context, application.InboxIdentity, time.Time) (bool, error) {
	panic("unused")
}


func (store *visibleImageInboxFake) CountUnreadInbox(context.Context, application.InboxQuery) (application.UnreadInboxCount, error) {
	panic("unused")
}

func (*visibleImageInboxFake) ListInboxCategoryIDs(context.Context, application.InboxQuery) ([]uint, error) {
	return nil, nil
}

type visibleMessageImageFilesFake struct {
	request application.VisibleMessageImage
	calls   int
}

func (files *visibleMessageImageFilesFake) UploadMessageImage(context.Context, application.MessageImageUpload) (application.TemporaryMessageImage, error) {
	panic("unused")
}

func (files *visibleMessageImageFilesFake) BindMessageImages(context.Context, application.MessageImageBinding) error {
	panic("unused")
}

func (files *visibleMessageImageFilesFake) OpenMessageImage(_ context.Context, request application.VisibleMessageImage) (application.MessageImageContent, error) {
	files.request = request
	files.calls++
	return application.MessageImageContent{Reader: io.NopCloser(strings.NewReader("image")), ContentType: "image/png", Size: 5}, nil
}

func TestMessageImageReadRequiresCurrentPublishedMessageVisibility(t *testing.T) {
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	inbox := &visibleImageInboxFake{item: application.InboxMessage{Message: domain.Message{ID: 41, LogicalID: "message-logical-id", Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished}}, visible: true}
	files := &visibleMessageImageFilesFake{}
	service := application.NewService(application.Dependencies{
		Inbox:         inbox,
		Organizations: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10, JoinedAt: now.Add(-time.Hour)}}}},
		Files:         files,
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})

	content, err := service.OpenVisibleMessageImage(context.Background(), application.MessageImageReadRequest{UserID: 7, MessageID: 41, ImageID: 9, RoleIDs: []uint{3}})
	if err != nil || content.ContentType != "image/png" || files.calls != 1 {
		t.Fatalf("OpenVisibleMessageImage() = %#v, %v; calls=%d", content, err, files.calls)
	}
	defer content.Reader.Close()
	if files.request != (application.VisibleMessageImage{ID: 9, MessageLogicalID: "message-logical-id"}) {
		t.Fatalf("image request = %#v", files.request)
	}
	if inbox.identity.UserID != 7 || inbox.identity.MessageID != 41 || inbox.identity.Memberships[0].OrganizationID != 10 {
		t.Fatalf("inbox identity = %#v", inbox.identity)
	}
}

func TestMessageImageReadRejectsInvisibleRevokedExpiredOrSlidOutMessage(t *testing.T) {
	now := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	expiredAt := now.Add(-time.Minute)
	for name, inbox := range map[string]*visibleImageInboxFake{
		"invisible":         {visible: false},
		"revoked":           {item: application.InboxMessage{Message: domain.Message{ID: 41, LogicalID: "message-logical-id", Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusRevoked}}, visible: true},
		"expired":           {item: application.InboxMessage{Message: domain.Message{ID: 41, LogicalID: "message-logical-id", Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusExpired}}, visible: true},
		"effective-expired": {item: application.InboxMessage{Message: domain.Message{ID: 41, LogicalID: "message-logical-id", Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, ExpiresAt: &expiredAt}}, visible: true},
	} {
		t.Run(name, func(t *testing.T) {
			files := &visibleMessageImageFilesFake{}
			service := application.NewService(application.Dependencies{
				Inbox:         inbox,
				Organizations: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10, JoinedAt: now.Add(-time.Hour)}}}},
				Files:         files,
				Clock:         application.ClockFunc(func() time.Time { return now }),
			})
			if _, err := service.OpenVisibleMessageImage(context.Background(), application.MessageImageReadRequest{UserID: 7, MessageID: 41, ImageID: 9}); !errors.Is(err, application.ErrNotFound) {
				t.Fatalf("OpenVisibleMessageImage() error = %v, want ErrNotFound", err)
			}
			if files.calls != 0 {
				t.Fatalf("opened image for %s message", name)
			}
		})
	}

	// End-to-end 100-item retention window check against real SQLite repository: 101st oldest announcement image is rejected.
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(messaginggorm.Models()...); err != nil {
		t.Fatalf("migrate Messaging models: %v", err)
	}
	repository := messaginggorm.NewRepository(db)
	baseTime := now.Add(-4 * time.Hour)
	var oldest, newest domain.Message
	for i := 1; i <= 101; i++ {
		publishedAt := baseTime.Add(time.Duration(i) * time.Minute)
		persisted, err := repository.PersistMessage(context.Background(), application.MessagePersistence{
			Message:   domain.Message{LogicalID: fmt.Sprintf("logical-img-%03d", i), OrganizationID: 10, SenderID: 7, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, Title: fmt.Sprintf("Image Notice %03d", i), BodyHTML: "<p>Body</p>", PublishAt: &publishedAt, AggregateVersion: 1},
			Audiences: []domain.AudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeOrganization}},
			Event:     &domain.MessageEvent{EventID: fmt.Sprintf("event-img-%03d", i), EventName: domain.EventNameMessagePublished, EventVersion: 1, OrganizationID: 10, OccurredAt: publishedAt, AggregateVersion: 1},
		})
		if err != nil {
			t.Fatalf("persist announcement %d: %v", i, err)
		}
		if i == 1 {
			oldest = persisted
		}
		newest = persisted
	}
	files := &visibleMessageImageFilesFake{}
	service := application.NewService(application.Dependencies{
		Inbox:         repository,
		Organizations: testOrganizationFake{memberships: map[uint][]application.OrganizationMembership{7: {{OrganizationID: 10, JoinedAt: baseTime.Add(-time.Hour)}}}},
		Files:         files,
		Clock:         application.ClockFunc(func() time.Time { return now }),
	})
	if _, err := service.OpenVisibleMessageImage(context.Background(), application.MessageImageReadRequest{UserID: 7, MessageID: oldest.ID, ImageID: 9}); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("slid-out announcement image error = %v, want ErrNotFound", err)
	}
	if files.calls != 0 {
		t.Fatalf("opened image for slid-out announcement")
	}
	content, err := service.OpenVisibleMessageImage(context.Background(), application.MessageImageReadRequest{UserID: 7, MessageID: newest.ID, ImageID: 9})
	if err != nil || content.ContentType != "image/png" || files.calls != 1 {
		t.Fatalf("newest announcement image = %#v, %v; calls=%d", content, err, files.calls)
	}
	_ = content.Reader.Close()
}
