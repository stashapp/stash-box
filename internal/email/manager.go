package email

import (
	"errors"
	"fmt"
	"time"

	"github.com/wneessen/go-mail"

	"github.com/stashapp/stash-box/internal/config"
)

// CooldownError keeps timing details private unless the caller owns the address.
type CooldownError struct {
	Wait time.Duration
}

func (e *CooldownError) Error() string {
	return "an email was recently sent to this address. Please wait before trying again"
}

type Manager struct {
	lastEmailed map[string]time.Time
}

func NewManager() *Manager {
	return &Manager{
		lastEmailed: make(map[string]time.Time),
	}
}

func (m *Manager) validateEmailCooldown(email string, now time.Time) error {
	cutoff := now.Add(-config.GetEmailCooldown())
	for address, sent := range m.lastEmailed {
		if !sent.After(cutoff) {
			delete(m.lastEmailed, address)
		}
	}

	if sent, found := m.lastEmailed[email]; found {
		remaining := sent.Sub(cutoff)
		wait := (remaining + time.Second - 1).Truncate(time.Second)
		return &CooldownError{Wait: wait}
	}
	return nil
}

func (m *Manager) Send(email, subject, text, html string) error {
	err := m.validateEmailCooldown(email, time.Now())
	if err != nil {
		return err
	}

	if len(config.GetMissingEmailSettings()) > 0 {
		return errors.New("email settings not configured")
	}

	message := mail.NewMsg()
	if err := message.FromFormat(config.GetTitle(), config.GetEmailFrom()); err != nil {
		return fmt.Errorf("failed to set From address: %w", err)
	}

	if err := message.To(email); err != nil {
		return fmt.Errorf("failed to set To address: %w", err)
	}

	message.Subject(subject)
	message.SetBodyString(mail.TypeTextPlain, text)
	message.AddAlternativeString(mail.TypeTextHTML, html)

	opts := []mail.Option{
		mail.WithPort(config.GetEmailPort()),
	}
	// Only send SMTP AUTH when credentials are configured. Many local relays
	// (and the e2e mock) don't speak AUTH at all; go-mail's default of always
	// asking would fail with "535 Authentication not implemented".
	if user := config.GetEmailUser(); user != "" {
		opts = append(opts,
			mail.WithSMTPAuth(mail.SMTPAuthPlain),
			mail.WithUsername(user),
			mail.WithPassword(config.GetEmailPassword()),
		)
	}
	switch config.GetEmailTLSMode() {
	case "opportunistic":
		opts = append(opts, mail.WithTLSPolicy(mail.TLSOpportunistic))
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	}
	client, err := mail.NewClient(config.GetEmailHost(), opts...)
	if err != nil {
		return fmt.Errorf("failed to create mail client: %w", err)
	}

	if err := client.DialAndSend(message); err != nil {
		return fmt.Errorf("failed to send mail: %w", err)
	}

	// add to email map
	m.lastEmailed[email] = time.Now()

	return nil
}
