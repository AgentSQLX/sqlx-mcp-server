package tokens

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

type patchRequest struct {
	Name         *string         `json:"name"`
	AllowExecute *bool           `json:"allow_execute"`
	Instances    json.RawMessage `json:"instances"`
}

// Validate instance existence outside manager locks, then serialize the update
// with instance deletion. Omitted fields are preserved by the transaction.
func (m *Manager) updateToken(ctx context.Context, id string, req patchRequest) (record, bool, error) {
	if req.Name != nil {
		name, err := normalizeName(*req.Name)
		if err != nil {
			return record{}, false, err
		}
		req.Name = &name
	}
	scopeChanged := len(req.Instances) > 0
	var instances []string
	var before []uint64
	if scopeChanged {
		if err := json.Unmarshal(req.Instances, &instances); err != nil {
			return record{}, false, &validationError{msg: "instances must be an array or null"}
		}
		if instances != nil && len(instances) > 0 {
			var err error
			instances, err = normalizeInstanceIDs(instances)
			if err != nil {
				return record{}, false, err
			}
			before = m.forgetCounts(instances)
			if err := m.requireInstances(ctx, instances); err != nil {
				return record{}, false, err
			}
		}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return record{}, false, ErrClosed
	}
	m.forgetMu.Lock()
	defer m.forgetMu.Unlock()
	if scopeChanged && len(instances) > 0 && !slices.Equal(before, m.forgetCountsLocked(instances)) {
		return record{}, false, ErrConflict
	}
	tx, err := m.store.db.BeginTx(ctx, nil)
	if err != nil {
		return record{}, false, err
	}
	defer tx.Rollback()
	rec := record{ID: id, Instances: []string{}}
	err = tx.QueryRowContext(ctx, `SELECT name, allow_execute, all_instances, created_at, EXISTS(SELECT 1 FROM token_secrets WHERE token_id = tokens.id) FROM tokens WHERE id = ?`, id).Scan(&rec.Name, &rec.AllowExecute, &rec.AllInstances, &rec.CreatedAt, &rec.CanCopy)
	if errors.Is(err, sql.ErrNoRows) {
		return record{}, false, nil
	}
	if err != nil {
		return record{}, false, err
	}
	if req.Name != nil {
		rec.Name = *req.Name
	}
	if req.AllowExecute != nil {
		rec.AllowExecute = *req.AllowExecute
	}
	if scopeChanged {
		rec.AllInstances = instances == nil
		if _, err := tx.ExecContext(ctx, `DELETE FROM token_instances WHERE token_id = ?`, id); err != nil {
			return record{}, false, err
		}
		for _, instance := range instances {
			if _, err := tx.ExecContext(ctx, `INSERT INTO token_instances(token_id, instance_id) VALUES (?, ?)`, id, instance); err != nil {
				return record{}, false, err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tokens SET name = ?, allow_execute = ?, all_instances = ? WHERE id = ?`, rec.Name, boolToInt(rec.AllowExecute), boolToInt(rec.AllInstances), id); err != nil {
		return record{}, false, err
	}
	scopes, err := readInstances(ctx, tx, id)
	if err != nil {
		return record{}, false, err
	}
	if scopes[id] != nil {
		rec.Instances = scopes[id]
	}
	if err := tx.Commit(); err != nil {
		return record{}, false, err
	}
	return rec, true, nil
}
