package auth

import (
	"fmt"
	"net/mail"
	"strings"

	"github.com/develoFavour/relay/internal/domain"
)

// ValidateSignup checks that email is a plain address and password meets
// the length policy. It returns domain.ErrInvalid so transports can map the
// failure to a 400 without duplicating validation rules.
func ValidateSignup(email, password string) error {
	if err := validateEmail(email); err != nil {
		return err
	}
	if len(password) < MinPasswordLength {
		return fmt.Errorf("%w: password must be at least %d characters", domain.ErrInvalid, MinPasswordLength)
	}
	if len(password) > MaxPasswordLength {
		return fmt.Errorf("%w: password must be at most %d characters", domain.ErrInvalid, MaxPasswordLength)
	}
	return nil
}

func validateEmail(email string) error {
	normalized := normalizeEmail(email)
	if normalized == "" || len(normalized) > maxEmailLength {
		return fmt.Errorf("%w: enter a valid email address", domain.ErrInvalid)
	}
	if strings.ContainsAny(normalized, " \t\r\n") {
		return fmt.Errorf("%w: enter a valid email address", domain.ErrInvalid)
	}
	// ParseAddress would accept a display name ("Relay <a@b.c>") or a
	// bare local part. Require the normalized input to be the bare address.
	addr, err := mail.ParseAddress(normalized)
	if err != nil || addr.Name != "" || addr.Address != normalized {
		return fmt.Errorf("%w: enter a valid email address", domain.ErrInvalid)
	}
	at := strings.LastIndexByte(normalized, '@')
	local, host := normalized[:at], normalized[at+1:]
	if len(local) == 0 || len(local) > 64 || len(host) > 253 {
		return fmt.Errorf("%w: enter a valid email address", domain.ErrInvalid)
	}
	if !strings.Contains(host, ".") {
		return fmt.Errorf("%w: enter a valid email address", domain.ErrInvalid)
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return fmt.Errorf("%w: enter a valid email address", domain.ErrInvalid)
		}
	}
	return nil
}
