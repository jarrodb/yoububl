// Package migrations embeds the goose migrations for the yoububl database.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed sql
var embedded embed.FS

// FS returns the migrations rooted at the sql directory.
func FS() fs.FS {
	sub, err := fs.Sub(embedded, "sql")
	if err != nil {
		// Unreachable: sql is embedded above.
		panic(err)
	}
	return sub
}

// Provider builds a goose provider over db. A Postgres session advisory
// lock serializes concurrent runs (several replicas' init containers).
func Provider(db *sql.DB) (*goose.Provider, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("migrations: session locker: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, FS(), goose.WithSessionLocker(locker))
	if err != nil {
		return nil, fmt.Errorf("migrations: provider: %w", err)
	}
	return p, nil
}

// Up applies every pending migration and returns how many ran. The caller
// owns db; Up does not close the provider, because goose's Provider.Close
// closes db.
func Up(ctx context.Context, db *sql.DB) (int, error) {
	p, err := Provider(db)
	if err != nil {
		return 0, err
	}
	res, err := p.Up(ctx)
	if err != nil {
		return 0, fmt.Errorf("migrations: up: %w", err)
	}
	return len(res), nil
}

// ErrDatabaseAhead means the database holds migrations this binary does not
// know: a newer release migrated it, and this one would mishandle the state
// the newer schema holds.
var ErrDatabaseAhead = errors.New("migrations: the database is ahead of this binary")

// CheckCurrent fails when the database's migration version is above the
// highest one embedded in this binary. It only reads, so it takes no
// migration lock: a starting replica does not wait on one that is migrating.
func CheckCurrent(ctx context.Context, db *sql.DB) error {
	p, err := goose.NewProvider(goose.DialectPostgres, db, FS())
	if err != nil {
		return fmt.Errorf("migrations: provider: %w", err)
	}
	have, err := p.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("migrations: database version: %w", err)
	}
	var known int64
	for _, s := range p.ListSources() {
		known = max(known, s.Version)
	}
	if have > known {
		return fmt.Errorf("%w: database at %d, binary knows up to %d", ErrDatabaseAhead, have, known)
	}
	return nil
}
