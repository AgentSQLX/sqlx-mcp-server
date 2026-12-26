package tokens

import (
	"context"
	"math/big"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNewTokenFormat(t *testing.T) {
	for range 64 {
		secret, err := newTokenSecret()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(secret, "sp-") || len(secret) != 28 {
			t.Fatalf("unexpected token format: prefix=%t length=%d", strings.HasPrefix(secret, "sp-"), len(secret))
		}
		for _, char := range secret[3:] {
			if !(char >= '0' && char <= '9' || char >= 'a' && char <= 'z') {
				t.Fatalf("unexpected token character %q", char)
			}
		}
		value, ok := new(big.Int).SetString(secret[3:], 36)
		if !ok || value.BitLen() > 128 {
			t.Fatal("token does not encode a 128-bit UUID")
		}
		id, err := uuid.FromBytes(value.FillBytes(make([]byte, 16)))
		if err != nil || id.Version() != 4 || id.Variant() != uuid.RFC4122 {
			t.Fatal("token does not preserve a complete RFC UUID v4")
		}
	}
}

func TestShortAndExistingTokensRemainUsableAfterRestart(t *testing.T) {
	m, dir := openTestManager(t, "")
	const oldSecret = "sqlmcp_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const previousSecret = "sp-0123456789abcdefghijklmnopqrstuv"
	for id, secret := range map[string]string{"old": oldSecret, "previous": previousSecret} {
		rec := record{ID: id, Name: id, AllInstances: true}
		if err := m.store.create(context.Background(), rec, digest(secret), secret); err != nil {
			t.Fatal(err)
		}
	}
	rec, newSecret := mustCreateToken(t, m, "new", false)
	if !strings.HasPrefix(newSecret, "sp-") || len(newSecret) != 28 {
		t.Fatal("creation did not use short format")
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for id, secret := range map[string]string{"old": oldSecret, "previous": previousSecret, rec.ID: newSecret} {
		if err := m.Authorize(secret, "app", "query"); err != nil {
			t.Fatalf("token %s not authorized: %v", id, err)
		}
		copied, status, err := m.secret(context.Background(), id)
		if err != nil || status != 200 || copied != secret {
			t.Fatalf("token %s could not be copied: status=%d error=%v", id, status, err)
		}
	}
}
