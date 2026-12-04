package domain

import "errors"

type MessageKind string

const (
	MessageKindAnnouncement MessageKind = "announcement"
)

type MessageStatus string

const (
	MessageStatusDraft     MessageStatus = "draft"
	MessageStatusScheduled MessageStatus = "scheduled"
	MessageStatusPublished MessageStatus = "published"
	MessageStatusExpired   MessageStatus = "expired"
	MessageStatusRevoked   MessageStatus = "revoked"
)

var (
	ErrInvalidMessageKind       = errors.New("invalid message kind")
	ErrInvalidMessageStatus     = errors.New("invalid message status")
	ErrInvalidMessageTransition = errors.New("invalid message status transition")
)

func InitialMessageStatus(kind MessageKind) (MessageStatus, error) {
	if kind != MessageKindAnnouncement {
		return "", ErrInvalidMessageKind
	}
	return MessageStatusDraft, nil
}

func CanTransitionMessage(kind MessageKind, from, to MessageStatus) bool {
	if !validMessageKind(kind) || !validMessageStatus(from) || !validMessageStatus(to) || from == to {
		return false
	}
	switch from {
	case MessageStatusDraft:
		return to == MessageStatusScheduled || to == MessageStatusPublished
	case MessageStatusScheduled:
		return to == MessageStatusDraft || to == MessageStatusPublished || to == MessageStatusExpired
	case MessageStatusPublished:
		return to == MessageStatusExpired || to == MessageStatusRevoked
	default:
		return false
	}
}

func TransitionMessage(kind MessageKind, from, to MessageStatus) (MessageStatus, error) {
	if !validMessageKind(kind) {
		return from, ErrInvalidMessageKind
	}
	if !validMessageStatus(from) || !validMessageStatus(to) {
		return from, ErrInvalidMessageStatus
	}
	if !CanTransitionMessage(kind, from, to) {
		return from, ErrInvalidMessageTransition
	}
	return to, nil
}

func validMessageKind(kind MessageKind) bool {
	return kind == MessageKindAnnouncement
}

func validMessageStatus(status MessageStatus) bool {
	switch status {
	case MessageStatusDraft, MessageStatusScheduled, MessageStatusPublished, MessageStatusExpired, MessageStatusRevoked:
		return true
	default:
		return false
	}
}
