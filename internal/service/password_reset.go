package service

import (
	"context"
	"errors"
	"time"

	"github.com/stashapp/stash-box/internal/email"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/pkg/logger"
)

const maxConcurrentResets = 8

// RequestPasswordReset uses the response delay to wait for capacity.
// Once admitted, delivery runs independently of the HTTP request.
func (f *Factory) RequestPasswordReset(ctx context.Context, input models.ResetPasswordInput) {
	if err := f.resets.Acquire(ctx, 1); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			logger.Error("Password reset delivery limit reached")
		}
		return
	}
	go func() {
		defer f.resets.Release(1)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := f.User().ResetPassword(ctx, input); err != nil {
			if _, cooldown := errors.AsType[*email.CooldownError](err); !cooldown {
				logger.Error("Password reset request failed")
			}
		}
	}()
}

// WaitForPasswordResets lets integration tests wait for background deliveries.
func (f *Factory) WaitForPasswordResets() {
	if err := f.resets.Acquire(context.Background(), maxConcurrentResets); err == nil {
		f.resets.Release(maxConcurrentResets)
	}
}
