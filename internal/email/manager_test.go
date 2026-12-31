package email

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stashapp/stash-box/internal/config"
	"github.com/stretchr/testify/require"
)

func TestEmailCooldownRemaining(t *testing.T) {
	original := config.C.EmailCooldown
	t.Cleanup(func() { config.C.EmailCooldown = original })
	config.C.EmailCooldown = 90

	m := NewManager()
	const address = "user@example.com"
	sent := time.Now()
	m.lastEmailed[address] = sent

	var cooldown *CooldownError
	require.ErrorAs(t, m.reserve(address, sent), &cooldown)
	require.Equal(t, 90*time.Second, cooldown.Wait)
	require.ErrorAs(t, m.reserve(address, sent.Add(89500*time.Millisecond)), &cooldown)
	require.Equal(t, time.Second, cooldown.Wait)
	require.NoError(t, m.reserve(address, sent.Add(90*time.Second)))
	require.NotContains(t, m.lastEmailed, address)
}

func TestConcurrentReservation(t *testing.T) {
	m := NewManager()
	var wg sync.WaitGroup
	var claimed atomic.Int32
	for range 32 {
		wg.Go(func() {
			if m.reserve("user@example.com", time.Now()) == nil {
				claimed.Add(1)
			}
		})
	}
	wg.Wait()
	require.EqualValues(t, 1, claimed.Load())
	require.NoError(t, m.reserve("other@example.com", time.Now()))
}
