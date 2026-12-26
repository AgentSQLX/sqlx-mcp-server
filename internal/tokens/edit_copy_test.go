package tokens

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCopySecretPersistsEncryptedAndRevokes(t *testing.T) {
	m, dir := openTestManager(t, "")
	rec, secret := mustCreateToken(t, m, "reader", false)
	var ciphertext []byte
	if err := m.store.db.QueryRow(`SELECT ciphertext FROM token_secrets WHERE token_id = ?`, rec.ID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, []byte(secret)) {
		t.Fatal("plaintext persisted")
	}
	info, err := os.Stat(filepath.Join(dir, "tokens.key"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("key permissions", err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	resp, body := apiRequest(t, srv, "GET", "/api/tokens/"+rec.ID+"/secret", nil)
	if resp.StatusCode != 200 || body["token"] != secret || resp.Header.Get("Cache-Control") == "" {
		t.Fatal(resp.StatusCode, body)
	}
	_, body = apiRequest(t, srv, "GET", "/api/tokens", nil)
	b, _ := json.Marshal(body)
	if bytes.Contains(b, []byte(secret)) {
		t.Fatal("list leaked secret")
	}
	if _, err := m.revokeToken(context.Background(), rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, status, _ := m.secret(context.Background(), rec.ID); status != 404 {
		t.Fatal(status)
	}
	if err := m.Authorize(secret, "x", "query"); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
}

func TestLegacyHashOnlyCopyAndPermissionChanges(t *testing.T) {
	m, _ := openTestManager(t, "")
	m.instanceIDs = func(context.Context) ([]string, error) { return []string{"app", "other"}, nil }
	rec, secret := mustCreateToken(t, m, "old", false)
	if _, err := m.store.db.Exec(`DELETE FROM token_secrets WHERE token_id = ?`, rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, status, _ := m.secret(context.Background(), rec.ID); status != 409 {
		t.Fatal(status)
	}
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	resp, body := apiRequest(t, srv, "PATCH", "/api/tokens/"+rec.ID, map[string]any{"allow_execute": true, "instances": []string{"app"}})
	if resp.StatusCode != 200 || body["editable"] != true || body["format"] != "opaque" {
		t.Fatal(resp.StatusCode, body)
	}
	if err := m.Authorize(secret, "app", "execute"); err != nil {
		t.Fatal(err)
	}
	if err := m.Authorize(secret, "other", "query"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	apiRequest(t, srv, "PATCH", "/api/tokens/"+rec.ID, map[string]any{"name": "renamed"})
	if err := m.Authorize(secret, "other", "query"); !errors.Is(err, ErrForbidden) {
		t.Fatal("name edit widened scope", err)
	}
	resp, _ = apiRequest(t, srv, "PATCH", "/api/tokens/"+rec.ID, map[string]any{"instances": []string{"missing"}})
	if resp.StatusCode != 400 {
		t.Fatal(resp.StatusCode)
	}
	resp, _ = apiRequest(t, srv, "PATCH", "/api/tokens/"+rec.ID, map[string]any{"instances": nil, "allow_execute": false})
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	if err := m.Authorize(secret, "other", "query"); err != nil {
		t.Fatal(err)
	}
	if err := m.Authorize(secret, "app", "execute"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func TestPermissionEditDetectsInstanceRecreation(t *testing.T) {
	m, _ := openTestManager(t, "")
	rec, secret := mustCreateToken(t, m, "reader", false)
	m.instanceIDs = func(ctx context.Context) ([]string, error) { return []string{"app"}, m.ForgetInstance(ctx, "app") }
	_, _, err := m.updateToken(context.Background(), rec.ID, patchRequest{Instances: json.RawMessage(`["app"]`)})
	if !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := m.Authorize(secret, "other", "query"); err != nil {
		t.Fatal("failed update changed scope", err)
	}
}

func TestEncryptedSecretBoundToTokenAndMissingKeyFailsClosed(t *testing.T) {
	m, dir := openTestManager(t, "")
	a, _ := mustCreateToken(t, m, "a", false)
	b, _ := mustCreateToken(t, m, "b", false)
	if _, err := m.store.db.Exec(`UPDATE token_secrets SET ciphertext = (SELECT ciphertext FROM token_secrets WHERE token_id = ?) WHERE token_id = ?`, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, status, err := m.secret(context.Background(), b.ID); status != 500 || err == nil {
		t.Fatal("secret swapped across token IDs", status, err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "tokens.key")); err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(dir, ""); err == nil {
		reopened.Close()
		t.Fatal("missing key must not be silently replaced")
	}
}
