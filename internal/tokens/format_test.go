package tokens

import (
	"context"
	"strings"
	"testing"
)

func TestNewTokenFormat(t *testing.T) {
	for range 64 {
		secret, err := newTokenSecret()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(secret, "sp-") || len(secret) != 35 {
			t.Fatalf("unexpected token format: prefix=%t length=%d", strings.HasPrefix(secret, "sp-"), len(secret))
		}
		for _, char := range secret[3:] {
			if !(char >= '0' && char <= '9' || char >= 'a' && char <= 'z') {
				t.Fatalf("unexpected token character %q", char)
			}
		}
	}
}

func TestShortAndExistingTokensRemainUsableAfterRestart(t *testing.T) {
	m, dir := openTestManager(t, "")
	const oldSecret = "sqlmcp_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	old := record{ID: "old", Name: "old", AllInstances: true}
	if err := m.store.create(context.Background(), old, digest(oldSecret), oldSecret); err != nil {
		t.Fatal(err)
	}
	rec, newSecret := mustCreateToken(t, m, "new", false)
	if !strings.HasPrefix(newSecret, "sp-") || len(newSecret) != 35 {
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
	for id, secret := range map[string]string{old.ID: oldSecret, rec.ID: newSecret} {
		if err := m.Authorize(secret, "app", "query"); err != nil {
			t.Fatalf("token %s not authorized: %v", id, err)
		}
		copied, status, err := m.secret(context.Background(), id)
		if err != nil || status != 200 || copied != secret {
			t.Fatalf("token %s could not be copied: status=%d error=%v", id, status, err)
		}
	}
}
