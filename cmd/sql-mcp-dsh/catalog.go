package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"

	"github.com/AgentSQLX/sqlx-mcp-server/internal/config"
	"github.com/AgentSQLX/sqlx-mcp-server/internal/routing"
)

// One immutable snapshot per stdio process. DSH replaces the process when
// settings change. Pools open lazily, independently for each instance.
type catalog map[string]config.DatabaseConfig

func (c catalog) List(context.Context) ([]config.DatabaseConfig, error) {
	rows := make([]config.DatabaseConfig, 0, len(c))
	for _, db := range c {
		rows = append(rows, db)
	}
	return rows, nil
}

func (c catalog) Resolve(_ context.Context, id string) (config.DatabaseConfig, error) {
	db, ok := c[id]
	if !ok {
		return config.DatabaseConfig{}, errors.New("unknown instance")
	}
	return db, nil
}

var validID = regexp.MustCompile(`^db-[a-f0-9]{12}$`)

func serveCatalog(ctx context.Context, raw string, in io.Reader, out io.Writer) error {
	var data struct {
		Default   string
		Instances []struct {
			ID, Name, Memo, DSN string
			ReadOnly            *bool `json:"readOnly"`
		}
	}
	invalid := errors.New("invalid DSH database configuration")
	if json.Unmarshal([]byte(raw), &data) != nil {
		return invalid
	}
	c := catalog{}
	writable := make(map[string]bool)
	for _, row := range data.Instances {
		if !validID.MatchString(row.ID) || c[row.ID].ID != "" {
			return invalid
		}
		// Older plugin versions did not store a flag and never enabled writes.
		readOnly := row.ReadOnly == nil || *row.ReadOnly
		if !readOnly {
			writable[row.ID] = true
		}
		conn, err := connection(row.DSN, readOnly)
		if err != nil {
			return invalid
		}
		c[row.ID] = config.DatabaseConfig{ID: row.ID, Name: row.Name, Memo: row.Memo, DSN: conn, MaxOpenConns: 1, MaxIdleConns: 1}
	}
	if _, ok := c[data.Default]; !ok {
		return invalid
	}
	router, err := routing.New(c)
	if err != nil {
		return invalid
	}
	defer router.Close()
	return listen(ctx, router.DSHStdio(data.Default, writable), in, out)
}
