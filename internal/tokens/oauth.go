package tokens

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"time"
)

// OAuth credentials never enter the recoverable API-key store. The active
// access/refresh pair belongs to one consent, not to a database user's login.
const oauthSchema = `
 CREATE TABLE oauth_clients (
   id TEXT PRIMARY KEY, issuer TEXT NOT NULL, metadata BLOB NOT NULL, expires INTEGER NOT NULL
 );
 CREATE TABLE oauth_grants (
   id TEXT PRIMARY KEY, issuer TEXT NOT NULL, client_id TEXT NOT NULL, client_name TEXT NOT NULL,
   resource TEXT NOT NULL, allow_execute INTEGER NOT NULL, device INTEGER NOT NULL,
   created INTEGER NOT NULL, expires INTEGER NOT NULL,
   access_hash TEXT UNIQUE, access_until INTEGER, refresh_hash TEXT UNIQUE
 );
 CREATE TABLE oauth_instances (
   grant_id TEXT NOT NULL, instance_id TEXT NOT NULL, PRIMARY KEY(grant_id, instance_id)
 );
 CREATE INDEX oauth_by_instance ON oauth_instances(instance_id);
 CREATE TABLE oauth_spent (hash TEXT PRIMARY KEY, grant_id TEXT NOT NULL);
 CREATE INDEX oauth_spent_grant ON oauth_spent(grant_id);
 CREATE TRIGGER oauth_delete AFTER DELETE ON oauth_grants BEGIN
   DELETE FROM oauth_instances WHERE grant_id=OLD.id;
   DELETE FROM oauth_spent WHERE grant_id=OLD.id;
 END;
 PRAGMA user_version = 4;`

const (
	oauthPrefix    = "oa_"
	accessLifetime = time.Hour
	grantLifetime  = 30 * 24 * time.Hour
	maxClients     = 4096
	// A registration lasts 90 days, or this long once it has been approved.
	approvedClientLifetime = 10 * 365 * 24 * time.Hour
)

// OAuthLifetime is how long a grant lasts from its exchange, with a refresh
// token or without one. Refreshing does not extend it.
func OAuthLifetime(offline bool) time.Duration {
	if offline {
		return grantLifetime
	}
	return accessLifetime
}

// EnableOAuth accepts access tokens for resources under these origins, which
// all name this server, and disables anonymous bootstrap. The first one is the
// issuer that registrations and grants are stored under; with another issuer
// they are no longer valid. Without origins, OAuth stays off. Called once
// during single-threaded startup, before serving HTTP.
func (m *Manager) EnableOAuth(origins ...string) {
	if len(origins) > 0 {
		m.oauthIssuer, m.oauthOrigins = origins[0], origins
	}
}

// SaveOAuthClient stores a registration. Anyone may register, so the table is
// bounded: a full one drops the entries that expire first, never approved ones
// before the others, which keeps strangers from locking new clients out. Grants
// do not depend on the entry.
func (m *Manager) SaveOAuthClient(ctx context.Context, id string, metadata []byte) error {
	tx, err := m.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now()
	if _, err = tx.ExecContext(ctx, `DELETE FROM oauth_clients WHERE expires<=?`, now.Unix()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM oauth_clients WHERE rowid IN (SELECT rowid FROM oauth_clients ORDER BY expires DESC, rowid DESC LIMIT -1 OFFSET ?)`, maxClients-1); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO oauth_clients(id,issuer,metadata,expires) VALUES(?,?,?,?)`, id, m.oauthIssuer, metadata, now.Add(90*24*time.Hour).Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// OAuthClient returns a registration. It grants nothing, so it holds under
// whatever name the server is reached: clients that keep their ID do not notice
// a change of the issuer.
func (m *Manager) OAuthClient(ctx context.Context, id string) ([]byte, error) {
	var data []byte
	err := m.store.db.QueryRowContext(ctx, `SELECT metadata FROM oauth_clients WHERE id=? AND expires>?`, id, time.Now().Unix()).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	return data, err
}

type OAuthGrant struct {
	ID           string `json:"id"`
	ClientID     string `json:"client_id"`
	ClientName   string `json:"client_name"`
	Resource     string `json:"resource"`
	AllowExecute bool   `json:"allow_execute"`
	Device       bool   `json:"device"`
	// Pending is an approval whose client has not collected its tokens yet.
	Pending   bool      `json:"pending"`
	Instances []string  `json:"instances"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ApproveOAuth pins the selected instances at consent, not at code exchange.
// ForgetInstance can therefore remove grants even before a client redeems its code.
func (m *Manager) ApproveOAuth(ctx context.Context, g OAuthGrant, until time.Time) (OAuthGrant, error) {
	ids, err := normalizeInstanceIDs(g.Instances)
	if err != nil {
		return OAuthGrant{}, err
	}
	before := m.forgetCounts(ids)
	if err := m.requireInstances(ctx, ids); err != nil {
		return OAuthGrant{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return OAuthGrant{}, ErrClosed
	}
	m.forgetMu.Lock()
	defer m.forgetMu.Unlock()
	if !slices.Equal(before, m.forgetCountsLocked(ids)) {
		return OAuthGrant{}, ErrConflict
	}
	tx, err := m.store.db.BeginTx(ctx, nil)
	if err != nil {
		return OAuthGrant{}, err
	}
	defer tx.Rollback()
	g.ID = rand.Text()
	g.CreatedAt = time.Now().UTC()
	g.ExpiresAt = until
	g.Instances = ids
	if _, err = tx.ExecContext(ctx, `DELETE FROM oauth_grants WHERE expires<=?`, g.CreatedAt.Unix()); err != nil {
		return OAuthGrant{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO oauth_grants(id,issuer,client_id,client_name,resource,allow_execute,device,created,expires) VALUES(?,?,?,?,?,?,?,?,?)`, g.ID, m.oauthIssuer, g.ClientID, g.ClientName, g.Resource, g.AllowExecute, g.Device, g.CreatedAt.Unix(), until.Unix()); err != nil {
		return OAuthGrant{}, err
	}
	for _, id := range ids {
		if _, err = tx.ExecContext(ctx, `INSERT INTO oauth_instances(grant_id,instance_id) VALUES(?,?)`, g.ID, id); err != nil {
			return OAuthGrant{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,'1') ON CONFLICT(key) DO UPDATE SET value='1'`, settingAuthEnabled); err != nil {
		return OAuthGrant{}, err
	}
	// Some clients never register again: keep the one that was just approved.
	if _, err = tx.ExecContext(ctx, `UPDATE oauth_clients SET expires=? WHERE id=?`, g.CreatedAt.Add(approvedClientLifetime).Unix(), g.ClientID); err != nil {
		return OAuthGrant{}, err
	}
	return g, tx.Commit()
}

func (m *Manager) RevokeOAuth(ctx context.Context, id string) (bool, error) {
	res, err := m.store.db.ExecContext(ctx, `DELETE FROM oauth_grants WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (m *Manager) OAuthGrants(ctx context.Context) ([]OAuthGrant, error) {
	rows, err := m.store.db.QueryContext(ctx, `SELECT g.id,client_id,client_name,resource,allow_execute,device,access_hash IS NULL,created,expires,i.instance_id
 FROM oauth_grants g JOIN oauth_instances i ON i.grant_id=g.id
 WHERE expires>? ORDER BY created DESC,g.id,i.instance_id`, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	grants := []OAuthGrant{}
	for rows.Next() {
		var g OAuthGrant
		var created, expires int64
		var id string
		if err := rows.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.Resource, &g.AllowExecute, &g.Device, &g.Pending, &created, &expires, &id); err != nil {
			return nil, err
		}
		n := len(grants)
		if n == 0 || grants[n-1].ID != g.ID {
			g.CreatedAt = time.Unix(created, 0).UTC()
			g.ExpiresAt = time.Unix(expires, 0).UTC()
			grants = append(grants, g)
		}
		last := &grants[len(grants)-1]
		last.Instances = append(last.Instances, id)
	}
	return grants, rows.Err()
}

// oauthPrincipal reads permissions, the audience and current membership in a
// single snapshot. No surviving instance means the credential has no access.
func (m *Manager) oauthPrincipal(ctx context.Context, hash string) (principal, error) {
	rows, err := m.store.db.QueryContext(ctx, `SELECT allow_execute,resource,instance_id FROM oauth_grants g
 JOIN oauth_instances i ON i.grant_id=g.id WHERE access_hash=? AND issuer=? AND access_until>? ORDER BY instance_id`, hash, m.oauthIssuer, time.Now().Unix())
	if err != nil {
		return principal{}, err
	}
	defer rows.Close()
	var p principal
	for rows.Next() {
		var id string
		if err := rows.Scan(&p.allowExecute, &p.resource, &id); err != nil {
			return principal{}, err
		}
		p.scope.instances = append(p.scope.instances, id)
	}
	if err := rows.Err(); err != nil {
		return principal{}, err
	}
	if len(p.scope.instances) == 0 {
		return principal{}, ErrUnauthorized
	}
	return p, nil
}

type OAuthTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
}

// ExchangeOAuth is called only after the protocol layer has consumed a valid
// authorization code or approved device code. The pending grant expires with it.
func (m *Manager) ExchangeOAuth(ctx context.Context, id string, offline bool) (OAuthTokens, error) {
	tx, err := m.store.db.BeginTx(ctx, nil)
	if err != nil {
		return OAuthTokens{}, err
	}
	defer tx.Rollback()
	var write bool
	now := time.Now().Unix()
	err = tx.QueryRowContext(ctx, `SELECT allow_execute FROM oauth_grants g WHERE id=? AND issuer=? AND expires>? AND access_hash IS NULL AND EXISTS (SELECT 1 FROM oauth_instances WHERE grant_id=g.id)`, id, m.oauthIssuer, now).Scan(&write)
	if errors.Is(err, sql.ErrNoRows) {
		return OAuthTokens{}, ErrUnauthorized
	}
	if err != nil {
		return OAuthTokens{}, err
	}
	return issue(ctx, tx, id, write, offline, now, now+int64(OAuthLifetime(offline)/time.Second))
}

// RefreshOAuth rotates both credentials atomically. Replaying an already
// rotated refresh token revokes the entire grant, including the latest pair.
// needWrite asks for the write scope: a read-only grant answers ErrForbidden
// and keeps its refresh token.
func (m *Manager) RefreshOAuth(ctx context.Context, refresh, client, resource string, needWrite bool) (OAuthTokens, error) {
	tx, err := m.store.db.BeginTx(ctx, nil)
	if err != nil {
		return OAuthTokens{}, err
	}
	defer tx.Rollback()
	hash := digest(refresh)
	now := time.Now().Unix()
	var id string
	var write bool
	var expires int64
	err = tx.QueryRowContext(ctx, `SELECT id,allow_execute,expires FROM oauth_grants g WHERE refresh_hash=? AND issuer=? AND client_id=? AND resource=? AND expires>? AND EXISTS (SELECT 1 FROM oauth_instances WHERE grant_id=g.id)`, hash, m.oauthIssuer, client, resource, now).Scan(&id, &write, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err = tx.ExecContext(ctx, `DELETE FROM oauth_grants WHERE issuer=? AND client_id=? AND id=(SELECT grant_id FROM oauth_spent WHERE hash=?)`, m.oauthIssuer, client, hash); err != nil {
			return OAuthTokens{}, err
		}
		if err = tx.Commit(); err != nil {
			return OAuthTokens{}, err
		}
		return OAuthTokens{}, ErrUnauthorized
	}
	if err != nil {
		return OAuthTokens{}, err
	}
	if needWrite && !write {
		return OAuthTokens{}, ErrForbidden
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO oauth_spent(hash,grant_id) VALUES(?,?)`, hash, id); err != nil {
		return OAuthTokens{}, err
	}
	return issue(ctx, tx, id, write, true, now, expires)
}

func issue(ctx context.Context, tx *sql.Tx, id string, write, offline bool, now, expires int64) (OAuthTokens, error) {
	p := OAuthTokens{TokenType: "Bearer", AccessToken: oauthPrefix + rand.Text() + rand.Text(), ExpiresIn: min(int64(accessLifetime/time.Second), expires-now), Scope: "mcp:read"}
	if write {
		p.Scope += " mcp:write"
	}
	var refreshHash any
	if offline {
		p.Scope += " offline_access"
		p.RefreshToken = "or_" + rand.Text() + rand.Text()
		refreshHash = digest(p.RefreshToken)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_grants SET access_hash=?,access_until=?,refresh_hash=?,expires=? WHERE id=?`, digest(p.AccessToken), now+p.ExpiresIn, refreshHash, expires, id); err != nil {
		return OAuthTokens{}, err
	}
	if err := tx.Commit(); err != nil {
		return OAuthTokens{}, err
	}
	return p, nil
}
