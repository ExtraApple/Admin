package httpadapter

import (
	"time"

	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
)

// MessageDTO is the public message representation. Markdown, object-storage
// paths, broker payloads, and credentials are intentionally not represented.
type AudienceRuleDTO struct {
	OrganizationID uint   `json:"organization_id"`
	Type           string `json:"type"`
	RoleID         uint   `json:"role_id,omitempty"`
	RoleName       string `json:"role_name,omitempty"`
}

type MessageDTO struct {
	ID               uint              `json:"id"`
	LogicalID        string            `json:"logical_id"`
	OrganizationID   uint              `json:"organization_id"`
	OrganizationName string            `json:"organization_name"`
	SenderID         uint              `json:"sender_id"`
	SenderName       string            `json:"sender_name,omitempty"`
	CategoryID       uint              `json:"category_id"`
	CategoryName     string            `json:"category_name"`
	CategoryCode     string            `json:"category_code,omitempty"`
	Kind             string            `json:"kind"`
	Status           string            `json:"status"`
	Title            string            `json:"title"`
	BodyHTML         string            `json:"body_html"`
	ImageIDs         []uint            `json:"image_ids,omitempty"`
	Audiences        []AudienceRuleDTO `json:"audiences,omitempty"`
	PublishAt        *time.Time        `json:"publish_at,omitempty"`
	ExpiresAt        *time.Time        `json:"expires_at,omitempty"`
	RevokedAt        *time.Time        `json:"revoked_at,omitempty"`
	ReadAt           *time.Time        `json:"read_at,omitempty"`
	Read             bool              `json:"read"`
	AggregateVersion uint64            `json:"aggregate_version"`
}

func toMessageDTO(item application.InboxMessage) MessageDTO {
	message := item.Message
	bodyHTML := message.BodyHTML
	var imageIDs []uint
	if message.Status == domain.MessageStatusPublished && len(item.ImageIDs) > 0 {
		imageIDs = append([]uint(nil), item.ImageIDs...)
	}
	if message.Status == domain.MessageStatusRevoked || message.Status == domain.MessageStatusExpired {
		bodyHTML = ""
		imageIDs = nil
	}
	return MessageDTO{
		ID: message.ID, LogicalID: message.LogicalID, OrganizationID: message.OrganizationID, OrganizationName: item.OrganizationName,
		SenderID: message.SenderID, CategoryID: message.CategoryID, CategoryName: item.CategoryName, Kind: string(message.Kind),
		Status: string(message.Status), Title: message.Title, BodyHTML: bodyHTML, ImageIDs: imageIDs,
		PublishAt: message.PublishAt, ExpiresAt: message.ExpiresAt, RevokedAt: message.RevokedAt,
		ReadAt: item.ReadAt, Read: item.ReadAt != nil, AggregateVersion: message.AggregateVersion,
	}
}

func toMessageDTOs(items []application.InboxMessage) []MessageDTO {
	result := make([]MessageDTO, len(items))
	for index, item := range items {
		result[index] = toMessageDTO(item)
	}
	return result
}

func toAdminMessageDTO(item application.ManagedAnnouncement) MessageDTO {
	message := item.Message
	var imageIDs []uint
	if len(item.ImageIDs) > 0 {
		imageIDs = append([]uint(nil), item.ImageIDs...)
	}
	var audiences []AudienceRuleDTO
	if len(item.Audiences) > 0 {
		audiences = make([]AudienceRuleDTO, len(item.Audiences))
		for index, rule := range item.Audiences {
			audiences[index] = AudienceRuleDTO{
				OrganizationID: rule.OrganizationID,
				Type:           string(rule.Type),
				RoleID:         rule.RoleID,
				RoleName:       rule.RoleName,
			}
		}
	}
	return MessageDTO{
		ID:               message.ID,
		LogicalID:        message.LogicalID,
		OrganizationID:   message.OrganizationID,
		OrganizationName: item.OrganizationName,
		SenderID:         message.SenderID,
		SenderName:       item.SenderName,
		CategoryID:       message.CategoryID,
		CategoryName:     item.CategoryName,
		CategoryCode:     item.CategoryCode,
		Kind:             string(message.Kind),
		Status:           string(message.Status),
		Title:            message.Title,
		BodyHTML:         message.BodyHTML,
		ImageIDs:         imageIDs,
		Audiences:        audiences,
		PublishAt:        message.PublishAt,
		ExpiresAt:        message.ExpiresAt,
		RevokedAt:        message.RevokedAt,
		AggregateVersion: message.AggregateVersion,
	}
}

func toAdminMessageDTOs(items []application.ManagedAnnouncement) []MessageDTO {
	result := make([]MessageDTO, len(items))
	for index, item := range items {
		result[index] = toAdminMessageDTO(item)
	}
	return result
}

type InboxResponse struct {
	Items  []MessageDTO `json:"items"`
	Total  int64        `json:"total"`
	Offset int          `json:"offset"`
	Limit  int          `json:"limit"`
}

type UnreadCountResponse struct {
	Announcement int64 `json:"announcement"`
	Total        int64 `json:"total"`
}

type DynamicAudienceTarget struct {
	OrganizationID uint   `json:"organization_id" binding:"required"`
	Type           string `json:"type" binding:"required"`
	RoleID         uint   `json:"role_id,omitempty"`
}

func (target DynamicAudienceTarget) domain() application.DynamicAudienceTarget {
	return application.DynamicAudienceTarget{OrganizationID: target.OrganizationID, Type: domain.AudienceType(target.Type), RoleID: target.RoleID}
}

func dynamicAudienceTargets(targets []DynamicAudienceTarget) []application.DynamicAudienceTarget {
	result := make([]application.DynamicAudienceTarget, len(targets))
	for index, target := range targets {
		result[index] = target.domain()
	}
	return result
}

type CreateAnnouncementRequest struct {
	CategoryCode string                  `json:"category_code" binding:"required"`
	Title        string                  `json:"title" binding:"required"`
	Markdown     string                  `json:"markdown" binding:"required"`
	Targets      []DynamicAudienceTarget `json:"targets"`
	AllUsers     bool                    `json:"all_users,omitempty"`
	PublishMode  string                  `json:"publish_mode,omitempty"`
	PublishAt    *time.Time              `json:"publish_at,omitempty"`
	ExpiresAt    *time.Time              `json:"expires_at,omitempty"`
	ImageIDs     []uint                  `json:"image_ids,omitempty"`
}

type EditAnnouncementRequest struct {
	CategoryCode string                  `json:"category_code,omitempty"`
	Title        string                  `json:"title" binding:"required"`
	Markdown     string                  `json:"markdown" binding:"required"`
	Targets      []DynamicAudienceTarget `json:"targets"`
	AllUsers     bool                    `json:"all_users,omitempty"`
	PublishAt    *time.Time              `json:"publish_at,omitempty"`
	ExpiresAt    *time.Time              `json:"expires_at,omitempty"`
	ImageIDs     []uint                  `json:"image_ids,omitempty"`
}

type PublishAnnouncementRequest struct {
	ImageIDs  []uint `json:"image_ids,omitempty"`
	Immediate bool   `json:"immediate,omitempty"`
}

type OrganizationOptionDTO struct {
	ID       uint   `json:"id"`
	ParentID uint   `json:"parent_id"`
	Name     string `json:"name"`
	Code     string `json:"code"`
	Sort     int    `json:"sort"`
	Status   int    `json:"status"`
}

type RoleOptionDTO struct {
	ID   uint   `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
	Sort int    `json:"sort"`
}

type AnnouncementOptionsResponse struct {
	AllOrganizations bool                    `json:"all_organizations"`
	Organizations    []OrganizationOptionDTO `json:"organizations"`
	Roles            []RoleOptionDTO         `json:"roles"`
	Categories       []MessageCategoryDTO    `json:"categories"`
}

type CategoryOptionsResponse struct {
	AllOrganizations bool                    `json:"all_organizations"`
	Organizations    []OrganizationOptionDTO `json:"organizations"`
}
type MessageCategoryDTO struct {
	ID               uint   `json:"id"`
	OrganizationID   uint   `json:"organization_id"`
	OrganizationName string `json:"organization_name,omitempty"`
	Code             string `json:"code"`
	Name             string `json:"name"`
	Sort             int    `json:"sort"`
	Enabled          bool   `json:"enabled"`
}

func toUserCategoryDTO(item application.UserMessageCategory) MessageCategoryDTO {
	dto := toCategoryDTO(item.Category)
	dto.OrganizationName = item.OrganizationName
	return dto
}

func toManagedCategoryDTO(item application.ManagedCategory) MessageCategoryDTO {
	dto := toCategoryDTO(item.Category)
	dto.OrganizationName = item.OrganizationName
	return dto
}

func toOrganizationOptionDTOs(items []application.OrganizationOption) []OrganizationOptionDTO {
	result := make([]OrganizationOptionDTO, len(items))
	for index, item := range items {
		result[index] = OrganizationOptionDTO{
			ID:       item.ID,
			ParentID: item.ParentID,
			Name:     item.Name,
			Code:     item.Code,
			Sort:     item.Sort,
			Status:   item.Status,
		}
	}
	return result
}

func toRoleOptionDTOs(items []application.RoleOption) []RoleOptionDTO {
	result := make([]RoleOptionDTO, len(items))
	for index, item := range items {
		result[index] = RoleOptionDTO{
			ID:   item.ID,
			Code: item.Code,
			Name: item.Name,
			Sort: item.Sort,
		}
	}
	return result
}

type CreateMessageCategoryRequest struct {
	OrganizationID uint   `json:"organization_id" binding:"required"`
	Code           string `json:"code" binding:"required"`
	Name           string `json:"name" binding:"required"`
	Sort           int    `json:"sort"`
	Enabled        bool   `json:"enabled"`
}

type UpdateMessageCategoryRequest struct {
	Name    *string `json:"name,omitempty"`
	Sort    *int    `json:"sort,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
}

type ManagedMessageListResponse struct {
	Items  []MessageDTO `json:"items"`
	Total  int64        `json:"total"`
	Offset int          `json:"offset"`
	Limit  int          `json:"limit"`
}

type CategoryListResponse struct {
	Items []MessageCategoryDTO `json:"items"`
	Total int64                `json:"total"`
}

type MessageOutboxDTO struct {
	ID              uint                `json:"id"`
	Event           domain.MessageEvent `json:"event"`
	Status          string              `json:"status"`
	RetryAttempt    int                 `json:"retry_attempt"`
	NextRetryAt     *time.Time          `json:"next_retry_at,omitempty"`
	LastFailureCode string              `json:"last_failure_code,omitempty"`
}

type MessageOutboxListResponse struct {
	Items  []MessageOutboxDTO `json:"items"`
	Total  int64              `json:"total"`
	Offset int                `json:"offset"`
	Limit  int                `json:"limit"`
}

type ConsumerDeadLetterListResponse struct {
	Items  []ConsumerDeadLetterDTO `json:"items"`
	Total  int64                   `json:"total"`
	Offset int                     `json:"offset"`
	Limit  int                     `json:"limit"`
}

type MessageImageUploadResponse struct {
	ID        uint      `json:"id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type ConsumerDeadLetterDTO struct {
	ID                    uint       `json:"id"`
	ConsumerName          string     `json:"consumer_name"`
	EventID               string     `json:"event_id"`
	OriginalQueue         string     `json:"original_queue"`
	EventName             string     `json:"event_name"`
	EventVersion          uint       `json:"event_version"`
	MessageCopyID         uint       `json:"message_copy_id"`
	OrganizationID        uint       `json:"organization_id"`
	AggregateVersion      uint64     `json:"aggregate_version"`
	RetryAttempt          int        `json:"retry_attempt"`
	Status                string     `json:"status"`
	ReplayCycle           uint       `json:"replay_cycle"`
	LastFailureCode       string     `json:"last_failure_code"`
	AudienceObservedCount int        `json:"audience_observed_count"`
	Invalid               bool       `json:"invalid"`
	Fingerprint           string     `json:"fingerprint,omitempty"`
	Replayable            bool       `json:"replayable"`
	FinalizedAt           *time.Time `json:"finalized_at,omitempty"`
}

type WebSocketTicketResponse struct {
	Ticket    string `json:"ticket"`
	ExpiresIn int    `json:"expires_in"`
}
