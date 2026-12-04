package httpadapter

import (
	"reflect"
	"testing"
	"time"

	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
)

func TestMessageDTOMapsRenderedContentAndReadStateWithoutMarkdown(t *testing.T) {
	readAt := time.Date(2026, 8, 24, 1, 2, 3, 0, time.UTC)
	message := application.InboxMessage{
		Message:          domain.Message{ID: 41, OrganizationID: 10, SenderID: 7, CategoryID: 3, Kind: domain.MessageKindAnnouncement, Status: domain.MessageStatusPublished, Title: "Notice", BodyHTML: "<p>Safe</p>", PublishAt: &readAt, AggregateVersion: 2},
		ReadAt:           &readAt,
		CategoryName:     "运维公告",
		OrganizationName: "总部",
		ImageIDs:         []uint{5, 8},
	}
	dto := toMessageDTO(message)
	if dto.ID != 41 || dto.OrganizationID != 10 || dto.OrganizationName != "总部" || dto.SenderID != 7 || dto.CategoryID != 3 || dto.CategoryName != "运维公告" || dto.Kind != string(domain.MessageKindAnnouncement) || dto.Status != string(domain.MessageStatusPublished) || dto.Title != "Notice" || dto.BodyHTML != "<p>Safe</p>" || !reflect.DeepEqual(dto.ImageIDs, []uint{5, 8}) || dto.ReadAt == nil || dto.AggregateVersion != 2 {
		t.Fatalf("message DTO = %#v", dto)
	}
	if dto.RevokedAt != nil || dto.ExpiresAt != nil {
		t.Fatalf("message DTO status fields = %#v", dto)
	}
}

func TestMessageDTORedactsBodyForRevokedOrExpiredMessages(t *testing.T) {
	for _, status := range []domain.MessageStatus{domain.MessageStatusRevoked, domain.MessageStatusExpired} {
		dto := toMessageDTO(application.InboxMessage{Message: domain.Message{Status: status, BodyHTML: "<p>private body</p>"}, CategoryName: "安全通告", OrganizationName: "总部", ImageIDs: []uint{9, 10}})
		if dto.Status != string(status) || dto.BodyHTML != "" || len(dto.ImageIDs) != 0 || dto.CategoryName != "安全通告" || dto.OrganizationName != "总部" {
			t.Fatalf("status %q DTO = %#v; body and image_ids must be redacted while keeping names", status, dto)
		}
	}
}

func TestAdminMessageDTOPreservesBodyAndMetadataAcrossAllStatuses(t *testing.T) {
	for _, status := range []domain.MessageStatus{
		domain.MessageStatusDraft,
		domain.MessageStatusScheduled,
		domain.MessageStatusPublished,
		domain.MessageStatusExpired,
		domain.MessageStatusRevoked,
	} {
		dto := toAdminMessageDTO(application.ManagedAnnouncement{
			Message:          domain.Message{ID: 41, LogicalID: "logical-41", OrganizationID: 10, SenderID: 7, CategoryID: 3, Kind: domain.MessageKindAnnouncement, Status: status, Title: "Admin Notice", BodyHTML: "<p>Full body</p>", AggregateVersion: 2},
			OrganizationName: "总部",
			CategoryName:     "安全通告",
			CategoryCode:     "security",
			SenderName:       "管理员",
			ImageIDs:         []uint{9, 10},
			Audiences:        []application.ManagedAudienceRule{{OrganizationID: 10, Type: domain.AudienceTypeRole, RoleID: 5, RoleName: "运维"}},
		})
		if dto.Status != string(status) || dto.BodyHTML != "<p>Full body</p>" || !reflect.DeepEqual(dto.ImageIDs, []uint{9, 10}) || dto.CategoryCode != "security" || dto.SenderName != "管理员" || len(dto.Audiences) != 1 || dto.Audiences[0].RoleName != "运维" {
			t.Fatalf("admin status %q DTO = %#v", status, dto)
		}
	}
}

func TestMessageRequestDTOsUseStableJSONFieldNames(t *testing.T) {
	request := CreateAnnouncementRequest{CategoryCode: "notice", Title: "hello", Markdown: "body"}
	if request.CategoryCode != "notice" || request.Title != "hello" || request.Markdown != "body" {
		t.Fatalf("announcement request = %#v", request)
	}
	if _, ok := reflect.TypeOf(MessageDTO{}).FieldByName("Markdown"); ok {
		t.Fatal("MessageDTO must not expose Markdown")
	}
	unreadType := reflect.TypeOf(UnreadCountResponse{})
	if _, ok := unreadType.FieldByName("Announcement"); !ok {
		t.Fatal("UnreadCountResponse must expose Announcement")
	}
	if _, ok := unreadType.FieldByName("Total"); !ok {
		t.Fatal("UnreadCountResponse must expose Total")
	}
	for _, removed := range []string{"Private", "Broadcast"} {
		if _, ok := unreadType.FieldByName(removed); ok {
			t.Fatalf("UnreadCountResponse must not expose removed field %s", removed)
		}
	}
}

func TestMessageWriteRequestDTOsCarryImageIDs(t *testing.T) {
	if got := (CreateAnnouncementRequest{ImageIDs: []uint{3}}).ImageIDs; len(got) != 1 || got[0] != 3 {
		t.Fatalf("announcement image IDs = %#v", got)
	}
	if got := (EditAnnouncementRequest{ImageIDs: []uint{4}}).ImageIDs; len(got) != 1 || got[0] != 4 {
		t.Fatalf("edit image IDs = %#v", got)
	}
	if got := (PublishAnnouncementRequest{ImageIDs: []uint{5}}).ImageIDs; len(got) != 1 || got[0] != 5 {
		t.Fatalf("publish image IDs = %#v", got)
	}
}
