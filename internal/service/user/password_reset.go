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

// PasswordResetLimiter shares the reset concurrency limit across user services.
type PasswordResetLimiter struct {
	slots *semaphore.Weighted
}

func NewPasswordResetLimiter() *PasswordResetLimiter {
	return &PasswordResetLimiter{slots: semaphore.NewWeighted(maxConcurrentResets)}
}

// RequestPasswordReset uses the response delay to wait for capacity.
// Once admitted, delivery runs independently of the HTTP request.
func (s *User) RequestPasswordReset(ctx context.Context, input models.ResetPasswordInput) {
	if err := s.resetLimiter.slots.Acquire(ctx, 1); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			logger.Error("Password reset delivery limit reached")
		}
		return
	}
	go func() {
		defer s.resetLimiter.slots.Release(1)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := s.ResetPassword(ctx, input); err != nil {
			if _, cooldown := errors.AsType[*email.CooldownError](err); !cooldown {
				logger.Error("Password reset request failed")
			}
		}
	}()
}

// WaitForPasswordResets lets integration tests wait for background deliveries.
func (s *User) WaitForPasswordResets() {
	if err := s.resetLimiter.slots.Acquire(context.Background(), maxConcurrentResets); err == nil {
		s.resetLimiter.slots.Release(maxConcurrentResets)
	}
}
