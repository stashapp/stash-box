package email

import (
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
	require.ErrorAs(t, m.validateEmailCooldown(address, sent), &cooldown)
	require.Equal(t, 90*time.Second, cooldown.Wait)
	require.ErrorAs(t, m.validateEmailCooldown(address, sent.Add(89500*time.Millisecond)), &cooldown)
	require.Equal(t, time.Second, cooldown.Wait)
	require.NoError(t, m.validateEmailCooldown(address, sent.Add(90*time.Second)))
	require.NotContains(t, m.lastEmailed, address)
}
