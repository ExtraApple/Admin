package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"strings"
	"time"

	"admin/internal/identity/domain"
)

const (
	emailVerificationLifetime = 15 * time.Minute
	emailVerificationQuota    = 3
	emailVerificationWindow   = time.Hour
)

type EmailVerifyOptions struct {
	Users  UserRepository
	Clock  func() time.Time
	Random io.Reader
}

type EmailVerifyService struct {
	credentials  EmailVerificationRepository
	transactions TransactionRunner
	users        UserRepository
	sender       VerificationEmailSender
	now          func() time.Time
	random       io.Reader
}

func NewEmailVerifyService(credentials EmailVerificationRepository, transactions TransactionRunner, opts EmailVerifyOptions) *EmailVerifyService {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	random := opts.Random
	if random == nil {
		random = rand.Reader
	}
	return &EmailVerifyService{
		credentials:  credentials,
		transactions: transactions,
		users:        opts.Users,
		now:          now,
		random:       random,
	}
}

func (service *EmailVerifyService) ConfigureSender(sender VerificationEmailSender) {
	service.sender = sender
}

// Enabled reports whether the deployment can send verification email. Confirm
// and cancel remain available when it is false.
func (service *EmailVerifyService) Enabled() bool {
	return service.sender != nil
}

func (service *EmailVerifyService) Cancel(ctx context.Context, userID uint, expectedPendingEmail string) error {
	expectedPendingEmail = strings.TrimSpace(expectedPendingEmail)
	if expectedPendingEmail == "" {
		return NewError(CodeEmailPendingStale, nil)
	}
	cleared, err := service.credentials.CancelPending(ctx, userID, expectedPendingEmail, service.now().UTC())
	if err != nil {
		return NewError(CodeInternalError, err)
	}
	if !cleared {
		return NewError(CodeEmailPendingStale, nil)
	}
	return nil
}

// Issue creates a new one-time credential. Created credentials remain in the
// repository after delivery failures so failed attempts consume the quota.
func (service *EmailVerifyService) Issue(ctx context.Context, userID uint, email string) (string, error) {
	now := service.now().UTC()
	issued, err := service.credentials.CountIssuedSince(ctx, userID, now.Add(-emailVerificationWindow))
	if err != nil {
		return "", NewError(CodeInternalError, err)
	}
	if issued >= emailVerificationQuota {
		return "", isEmailRateLimited()
	}

	rawToken := make([]byte, 32)
	if _, err := io.ReadFull(service.random, rawToken); err != nil {
		return "", NewError(CodeInternalError, err)
	}
	tokenHash := sha256.Sum256(rawToken)
	credential := domain.EmailVerificationCredential{
		UserID:    userID,
		Email:     email,
		TokenHash: hex.EncodeToString(tokenHash[:]),
		CreatedAt: now,
		ExpiresAt: now.Add(emailVerificationLifetime),
	}
	var admitted bool
	operation := func(tx context.Context) error {
		var operationErr error
		admitted, operationErr = service.credentials.IssueCredential(tx, credential, now.Add(-emailVerificationWindow), emailVerificationQuota)
		return operationErr
	}
	if service.transactions != nil {
		if err := service.transactions.Run(ctx, operation); err != nil {
			return "", NewError(CodeInternalError, err)
		}
	} else if err := operation(ctx); err != nil {
		return "", NewError(CodeInternalError, err)
	}
	if !admitted {
		return "", isEmailRateLimited()
	}
	return base64.RawURLEncoding.EncodeToString(rawToken), nil
}

func isEmailRateLimited() *Error {
	return &Error{Code: CodeEmailVerificationRateLimited, Details: ErrorDetails{RetryAfterSeconds: int(emailVerificationWindow / time.Second)}}
}

func (service *EmailVerifyService) Cleanup(ctx context.Context) error {
	before := service.now().UTC().Add(-24 * time.Hour)
	if err := service.credentials.DeleteTerminalBefore(ctx, before); err != nil {
		return NewError(CodeInternalError, err)
	}
	return nil
}

func (service *EmailVerifyService) Invalidate(ctx context.Context, userID uint, email string) error {
	if err := service.credentials.InvalidateActive(ctx, userID, email, service.now().UTC()); err != nil {
		return NewError(CodeInternalError, err)
	}
	return nil
}

func (service *EmailVerifyService) Confirm(ctx context.Context, userID uint, token string) error {
	rawToken, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(rawToken) != 32 {
		return ErrEmailVerificationInvalid
	}
	digest := sha256.Sum256(rawToken)
	now := service.now().UTC()
	var outcome EmailVerificationConfirmation
	operation := func(tx context.Context) error {
		var operationErr error
		outcome, operationErr = service.credentials.Confirm(tx, userID, hex.EncodeToString(digest[:]), now)
		return operationErr
	}
	if service.transactions != nil {
		err = service.transactions.Run(ctx, operation)
	} else {
		err = operation(ctx)
	}
	if err == nil {
		if outcome.Conflict {
			return NewError(CodeConflict, nil)
		}
		return nil
	}
	if code, ok := CodeOf(err); ok && code == CodeEmailVerificationInvalid {
		return err
	}
	return NewError(CodeInternalError, err)
}

func (service *EmailVerifyService) Send(ctx context.Context, userID uint, email string) error {
	if service.sender == nil {
		return NewError(CodeEmailVerificationDisabled, nil)
	}
	token, err := service.Issue(ctx, userID, email)
	if err != nil {
		return err
	}
	if err := service.sender.SendVerification(ctx, email, token); err != nil {
		_ = service.Invalidate(ctx, userID, email)
		return NewError(CodeEmailVerificationDeliveryFailed, err)
	}
	return nil
}

func (service *EmailVerifyService) Resend(ctx context.Context, userID uint) error {
	if service.users == nil {
		return NewError(CodeInternalError, nil)
	}
	user, err := service.users.FindByID(ctx, userID)
	if err != nil {
		return ErrUserNotFound
	}
	if !user.Enabled() {
		return NewError(CodeAccountDisabled, nil)
	}
	if user.EmailVerifiedAt != nil && user.PendingEmail == "" {
		return NewError(CodeConflict, nil)
	}
	target := user.PendingEmail
	if target == "" {
		target = user.Email
	}
	return service.Send(ctx, userID, target)
}
