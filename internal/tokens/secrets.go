package tokens

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func openSecretKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		f, e := os.CreateTemp(filepath.Dir(path), ".tokens-key-*")
		if e != nil {
			return nil, e
		}
		defer os.Remove(f.Name())
		_, err = f.Write(key)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if err := os.Link(f.Name(), path); errors.Is(err, os.ErrExist) {
			return openSecretKey(path)
		} else if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("tokens: invalid encryption key")
	}
	if err := os.Chmod(path, 0600); err != nil {
		return nil, err
	}
	return key, nil
}

func secretCipher(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
func sealSecret(key []byte, id, secret string) ([]byte, error) {
	aead, err := secretCipher(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, []byte(secret), []byte(id)), nil
}
func (m *Manager) secret(ctx context.Context, id string) (string, int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return "", 500, ErrClosed
	}
	var ciphertext []byte
	err := m.store.db.QueryRowContext(ctx, `SELECT ciphertext FROM token_secrets WHERE token_id = ?`, id).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		var exists bool
		if err := m.store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tokens WHERE id = ?)`, id).Scan(&exists); err != nil {
			return "", 500, err
		}
		if !exists {
			return "", 404, errors.New("token not found")
		}
		return "", 409, errors.New("this token was stored as a hash and cannot be recovered; create a replacement")
	}
	if err != nil {
		return "", 500, err
	}
	aead, err := secretCipher(m.store.key)
	if err != nil {
		return "", 500, err
	}
	if len(ciphertext) < aead.NonceSize() {
		return "", 500, errors.New("tokens: invalid encrypted secret")
	}
	plain, err := aead.Open(nil, ciphertext[:aead.NonceSize()], ciphertext[aead.NonceSize():], []byte(id))
	if err != nil {
		return "", 500, fmt.Errorf("tokens: cannot decrypt secret")
	}
	return string(plain), 200, nil
}
