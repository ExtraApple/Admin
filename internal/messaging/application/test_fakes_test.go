package application_test

import (
	"context"

	"admin/internal/messaging/application"
	"admin/internal/messaging/domain"
)

type testMessageStoreFake struct {
	persistence application.MessagePersistence
	calls       int
}

func (store *testMessageStoreFake) PersistMessage(_ context.Context, persistence application.MessagePersistence) (domain.Message, error) {
	store.calls++
	store.persistence = persistence
	persistence.Message.ID = 41
	return persistence.Message, nil
}

func (*testMessageStoreFake) FindMessage(context.Context, uint) (domain.Message, error) {
	panic("unused")
}

func (*testMessageStoreFake) ListMessages(context.Context, application.MessageListQuery) ([]domain.Message, int64, error) {
	panic("unused")
}

func (*testMessageStoreFake) ChangeMessage(context.Context, application.MessageChange) (domain.Message, error) {
	panic("unused")
}

func (*testMessageStoreFake) ListAudienceRules(context.Context, uint) ([]domain.AudienceRule, error) {
	panic("unused")
}

func (*testMessageStoreFake) DeleteDraftMessage(context.Context, uint, uint64) (bool, error) {
	panic("unused")
}

func (*testMessageStoreFake) ListAudienceRulesByMessageIDs(context.Context, []uint) (map[uint][]domain.AudienceRule, error) {
	panic("unused")
}

type testMessageFilesFake struct {
	binding application.MessageImageBinding
}

func (*testMessageFilesFake) UploadMessageImage(context.Context, application.MessageImageUpload) (application.TemporaryMessageImage, error) {
	panic("unused")
}

func (files *testMessageFilesFake) BindMessageImages(_ context.Context, binding application.MessageImageBinding) error {
	files.binding = binding
	return nil
}

func (*testMessageFilesFake) OpenMessageImage(context.Context, application.VisibleMessageImage) (application.MessageImageContent, error) {
	panic("unused")
}

type testIdentityFake struct {
	users map[uint]application.IdentityUser
}

func (identity testIdentityFake) LookupUser(_ context.Context, id uint) (application.IdentityUser, error) {
	user, ok := identity.users[id]
	if !ok {
		return application.IdentityUser{}, application.ErrNotFound
	}
	return user, nil
}

func (testIdentityFake) LookupVerifiedEmail(context.Context, uint) (application.VerifiedEmail, bool, error) {
	return application.VerifiedEmail{}, false, nil
}

type testOrganizationFake struct {
	memberships map[uint][]application.OrganizationMembership
}

func (organization testOrganizationFake) Memberships(_ context.Context, userID uint) ([]application.OrganizationMembership, error) {
	return organization.memberships[userID], nil
}

func (testOrganizationFake) DescendantOrganizationIDs(context.Context, []uint) ([]uint, error) {
	panic("unused")
}

func (testOrganizationFake) MemberUserIDs(context.Context, uint) ([]uint, error) {
	panic("unused")
}

func (testOrganizationFake) RoleMemberUserIDs(context.Context, uint, uint) ([]uint, error) {
	panic("unused")
}
