package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestHashAndVerifyPassword(t *testing.T) {
	t.Parallel()

	const password = "correct horse battery staple"
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("hash is not argon2id PHC: %q", hash)
	}

	ok, err := VerifyPassword(password, hash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(correct) = %v, %v", ok, err)
	}

	ok, err = VerifyPassword("wrong password", hash)
	if err != nil || ok {
		t.Fatalf("VerifyPassword(wrong) = %v, %v", ok, err)
	}

	if _, err := VerifyPassword("x", "not-a-hash"); !errors.Is(err, ErrInvalidHash) {
		t.Fatalf("malformed hash error = %v, want ErrInvalidHash", err)
	}
}

func TestSessionToken(t *testing.T) {
	t.Parallel()

	first, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken: %v", err)
	}
	second, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken: %v", err)
	}
	if first == second {
		t.Fatal("tokens must be unique")
	}
	hash := HashToken(first)
	if hash == first || len(hash) != 64 {
		t.Fatalf("unexpected token hash %q", hash)
	}
}
