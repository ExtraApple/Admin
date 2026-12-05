package application

import (
	"context"
	"io"
	"time"
)

// IdentityReader is the Messaging-owned view of Identity capabilities. It
// excludes persistence, credentials, and email-verification internals.
type IdentityReader interface {
	LookupUser(context.Context, uint) (IdentityUser, error)
	LookupVerifiedEmail(context.Context, uint) (VerifiedEmail, bool, error)
}

// IdentityNamesReader is an optional facet used to resolve sender display
// names in administrative announcement views without exposing PII.
type IdentityNamesReader interface {
	LookupUserDisplayNames(context.Context, []uint) (map[uint]string, error)
}

// IdentityUser is the minimum identity fact required to address or validate a
// Messaging participant.
type IdentityUser struct {
	ID          uint
	DisplayName string
	Enabled     bool
}

// VerifiedEmail is the only email address a notification adapter may receive.
type VerifiedEmail struct {
	Address string
}

// OrganizationAudienceReader is the Messaging-owned view of current
// organization membership, descendant scope, and role audience membership.
type OrganizationAudienceReader interface {
	Memberships(context.Context, uint) ([]OrganizationMembership, error)
	DescendantOrganizationIDs(context.Context, []uint) ([]uint, error)
	MemberUserIDs(context.Context, uint) ([]uint, error)
	RoleUserIDs(context.Context, uint) ([]uint, error)
}

// resolveRoleMemberUserIDs computes the intersection between current members of
// organizationID and current assignees of roleID within Messaging Application.
func resolveRoleMemberUserIDs(ctx context.Context, organizations OrganizationAudienceReader, organizationID, roleID uint) ([]uint, error) {
	organizationUsers, err := organizations.MemberUserIDs(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	roleUsers, err := organizations.RoleUserIDs(ctx, roleID)
	if err != nil {
		return nil, err
	}
	members := make(map[uint]struct{}, len(organizationUsers))
	for _, userID := range organizationUsers {
		members[userID] = struct{}{}
	}
	result := make([]uint, 0, len(roleUsers))
	for _, userID := range roleUsers {
		if _, ok := members[userID]; ok {
			result = append(result, userID)
		}
	}
	return result, nil
}

// UserRoleIDsReader is an optional facet used to resolve current role filters.
type UserRoleIDsReader interface {
	RoleIDs(context.Context, uint) ([]uint, error)
}

// OrganizationNamesReader is an optional facet used to resolve display names
// for organizations referenced by visible inbox announcements and categories.
type OrganizationNamesReader interface {
	OrganizationNames(context.Context, []uint) (map[uint]string, error)
}

// OrganizationOption is the Messaging-owned summary of a managed organization
// returned by administrative form option endpoints.
type OrganizationOption struct {
	ID       uint
	ParentID uint
	Name     string
	Code     string
	Sort     int
	Status   int
}

// OrganizationCatalogReader is an optional facet used to load managed
// organization metadata for administrative announcement and category forms.
type OrganizationCatalogReader interface {
	ManagedOrganizationSummaries(context.Context, []uint) ([]OrganizationOption, error)
}

// RoleOption is the Messaging-owned summary of a selectable audience role.
type RoleOption struct {
	ID   uint
	Code string
	Name string
	Sort int
}

// AudienceRoleReader is an optional facet used to list selectable audience
// roles and resolve historical role names for administrative views.
type AudienceRoleReader interface {
	ListSelectableRoles(context.Context) ([]RoleOption, error)
	RoleNames(context.Context, []uint) (map[uint]string, error)
}

// OrganizationMembership captures the current membership instant used to
// initialize first-visible announcement state.
type OrganizationMembership struct {
	OrganizationID uint
	JoinedAt       time.Time
}

// AuthorizationReader is the Messaging-owned authorization boundary. It
// exposes permission decisions and resource scope, not persistence models.
type AuthorizationReader interface {
	HasPermission(context.Context, uint, string) (bool, error)
	OrganizationScope(context.Context, uint) (MessageOrganizationScope, error)
}

// MessageOrganizationScope is the organization set an operator may manage.
type MessageOrganizationScope struct {
	All             bool
	OrganizationIDs []uint
}

// MessageImageFiles is the Messaging-owned view of Files. It provides only
// temporary upload, atomic binding, and an already-authorized content read.
type MessageImageFiles interface {
	UploadMessageImage(context.Context, MessageImageUpload) (TemporaryMessageImage, error)
	BindMessageImages(context.Context, MessageImageBinding) error
	OpenMessageImage(context.Context, VisibleMessageImage) (MessageImageContent, error)
}

// MessageImageIDsReader is an optional facet used to resolve ordered validated
// bound image IDs for published announcements without exposing storage details.
type MessageImageIDsReader interface {
	ListBoundMessageImageIDs(context.Context, []string) (map[string][]uint, error)
}

// MessageImageUpload is an unbound image owned by its uploader until binding.
type MessageImageUpload struct {
	UploaderID            uint
	FileName, ContentType string
	Size                  int64
	Reader                io.Reader
}

// TemporaryMessageImage is a validated unbound File Record.
type TemporaryMessageImage struct {
	ID        uint
	ExpiresAt time.Time
}

// MessageImageBinding atomically gives selected temporary images one logical
// message owner. Files accepts only unexpired images owned by ActorID.
type MessageImageBinding struct {
	ActorID          uint
	MessageLogicalID string
	ImageIDs         []uint
}

// VisibleMessageImage is constructed after Messaging determines visibility.
type VisibleMessageImage struct {
	ID               uint
	MessageLogicalID string
}

// MessageImageContent contains a validated image stream and canonical MIME.
type MessageImageContent struct {
	Reader      io.ReadCloser
	ContentType string
	Size        int64
}

// MessagingMetrics is a best-effort operational observation seam. Its method
// never returns an error and never influences persistence or acknowledgement.
type MessagingMetrics interface {
	RecordConsumerDLQPending(context.Context, ConsumerDLQPendingObservation)
}

// ConsumerDLQPendingObservation contains only safe failure dimensions.
type ConsumerDLQPendingObservation struct {
	ConsumerName     string
	FailureCode      string
	PendingCount     int64
	OldestPendingAge time.Duration
}
