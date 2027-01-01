package user

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/stashapp/stash-box/internal/email"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/pkg/logger"
)

const maxConcurrentResets = 8
const maxConcurrentRegistrations = 8

// AccountMailLimiter bounds registration and password reset work independently across user services.
type AccountMailLimiter struct {
	resets        *semaphore.Weighted
	registrations *semaphore.Weighted
}

func NewAccountMailLimiter() *AccountMailLimiter {
	return &AccountMailLimiter{
		resets:        semaphore.NewWeighted(maxConcurrentResets),
		registrations: semaphore.NewWeighted(maxConcurrentRegistrations),
	}
}

// RequestPasswordReset uses the response delay to wait for capacity.
// Once admitted, delivery runs independently of the HTTP request.
func (s *User) RequestPasswordReset(ctx context.Context, input models.ResetPasswordInput) {
	if err := s.mailLimiter.resets.Acquire(ctx, 1); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			logger.Error("Password reset delivery limit reached")
		}
		return
	}
	go func() {
		defer s.mailLimiter.resets.Release(1)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if err := s.ResetPassword(ctx, input); err != nil {
			if _, cooldown := errors.AsType[*email.CooldownError](err); !cooldown {
				logger.InternalError(logger.WithContext(ctx), err, "Password reset request failed")
			}
		}
	}()
}

// WaitForPasswordResets lets integration tests wait for background deliveries.
func (s *User) WaitForPasswordResets() {
	if err := s.mailLimiter.resets.Acquire(context.Background(), maxConcurrentResets); err == nil {
		s.mailLimiter.resets.Release(maxConcurrentResets)
	}
}

// WaitForRegistrations waits until all background registration deliveries finish.
func (s *User) WaitForRegistrations() {
	if err := s.mailLimiter.registrations.Acquire(context.Background(), maxConcurrentRegistrations); err == nil {
		s.mailLimiter.registrations.Release(maxConcurrentRegistrations)
	}
}
