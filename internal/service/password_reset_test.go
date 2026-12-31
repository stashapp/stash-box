package service

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
)

func TestUserServicesSharePasswordResetLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fac := NewFactory(nil, nil)
		defer fac.CloseSearch()

		started := make(chan struct{}, 9)
		release := make(chan struct{})
		fac.withTxn = func(context.Context, func(*queries.Queries) error) error {
			started <- struct{}{}
			<-release
			return nil
		}

		var requests sync.WaitGroup
		for range 9 {
			requests.Go(func() {
				fac.User().RequestPasswordReset(t.Context(), models.ResetPasswordInput{})
			})
		}
		synctest.Wait()
		if got := len(started); got != 8 {
			t.Errorf("expected 8 concurrent resets, got %d", got)
		}
		close(release)
		requests.Wait()
		fac.User().WaitForPasswordResets()
		if got := len(started); got != 9 {
			t.Errorf("expected all 9 resets to run, got %d", got)
		}
	})
}
