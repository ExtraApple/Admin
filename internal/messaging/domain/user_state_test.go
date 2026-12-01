package domain_test

import (
	"testing"
	"time"

	"admin/internal/messaging/domain"
)

func TestMessageUserStateUnreadAndReadSemantics(t *testing.T) {
	state := domain.MessageUserState{MessageID: 1, UserID: 2}
	if !state.Unread() {
		t.Fatal("message user state without ReadAt must be unread")
	}
	readAt := time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC)
	state.ReadAt = &readAt
	if state.Unread() {
		t.Fatal("message user state with ReadAt must be read")
	}
	if err := domain.ValidateMessageUserState(state); err != nil {
		t.Fatalf("ValidateMessageUserState() error = %v", err)
	}
}
func TestAnnouncementBeforeAudienceEntryIsInitiallyRead(t *testing.T) {
	publishedAt := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	enteredBeforePublish := publishedAt.Add(-time.Hour)
	enteredAfterPublish := publishedAt.Add(time.Hour)
	if domain.ShouldInitializeMessageUnread(publishedAt, enteredAfterPublish) {
		t.Fatal("announcement published before audience entry must be initially read")
	}
	if !domain.ShouldInitializeMessageUnread(publishedAt, enteredBeforePublish) {
		t.Fatal("announcement published after audience entry must be initially unread")
	}
}

func TestMessageUserStateRejectsNonAnnouncementKinds(t *testing.T) {
	for _, kind := range []domain.MessageKind{"private", "broadcast"} {
		state := domain.MessageUserState{MessageID: 1, UserID: 2, Kind: kind}
		if err := domain.ValidateMessageUserState(state); err != domain.ErrMessageUserStateInvalid {
			t.Fatalf("ValidateMessageUserState(%q) error = %v, want ErrMessageUserStateInvalid", kind, err)
		}
	}
}
