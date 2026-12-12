// Package testdb starts one Postgres testcontainer per test binary,
// migrates a template database once, and gives each test its own clone
// (CREATE DATABASE ... TEMPLATE). Import it only from tests, and call
// Cleanup from TestMain after m.Run.
package testdb

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/jarrodb/yoububl/api/internal/db"
	"github.com/jarrodb/yoububl/api/internal/migrations"
)

const (
	image            = "postgres:18-alpine"
	templateDatabase = "yoububl_template"
)

var (
	once      sync.Once
	setupErr  error
	container *postgres.PostgresContainer
	adminDSN  string
	adminPool *db.Pool
	seq       atomic.Uint64
)

func ensure(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("short mode: skipping testcontainers test")
	}

	once.Do(func() {
		ctx := context.Background()
		// Every test has its own pool and many run at once: raise the server's
		// connection limit well above what they open together, so a burst of
		// parallel tests never meets "too many clients".
		ctr, err := postgres.Run(ctx, image,
			testcontainers.WithCmd("postgres", "-c", "max_connections=1000"),
			postgres.WithDatabase("yoububl"),
			postgres.WithUsername("yoububl"),
			postgres.WithPassword("yoububl"),
			postgres.BasicWaitStrategies(),
		)
		if err != nil {
			setupErr = fmt.Errorf("start postgres: %w", err)
			return
		}
		container = ctr

		if adminDSN, err = ctr.ConnectionString(ctx, "sslmode=disable"); err != nil {
			setupErr = fmt.Errorf("connection string: %w", err)
			return
		}
		if adminPool, err = db.New(ctx, adminDSN); err != nil {
			setupErr = fmt.Errorf("admin pool: %w", err)
			return
		}
		if _, err := adminPool.Exec(ctx, `CREATE DATABASE `+templateDatabase); err != nil {
			setupErr = fmt.Errorf("create template: %w", err)
			return
		}
		setupErr = migrateTemplate(ctx)
	})

	if setupErr != nil {
		t.Fatalf("testdb: %v", setupErr)
	}
}

// migrateTemplate migrates the template and closes its connection, since
// Postgres refuses to clone a template with open sessions.
func migrateTemplate(ctx context.Context) error {
	dsn, err := withDatabase(adminDSN, templateDatabase)
	if err != nil {
		return err
	}
	pool, err := db.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("template pool: %w", err)
	}
	defer pool.Close()

	sqlDB := pool.Stdlib()
	defer sqlDB.Close() //nolint:errcheck // adapter only

	if _, err := migrations.Up(ctx, sqlDB); err != nil {
		return err
	}
	return nil
}

// New returns a pool to a fresh, migrated database, dropped at cleanup.
func New(t *testing.T) *db.Pool {
	t.Helper()
	pool, _ := create(t, templateDatabase)
	return pool
}

// NewEmpty returns a pool to a fresh, unmigrated database.
func NewEmpty(t *testing.T) *db.Pool {
	t.Helper()
	pool, _ := create(t, "")
	return pool
}

// NewURL is New for code that takes a database URL (the commands): it
// returns the URL of a fresh database, unmigrated when migrated is false.
func NewURL(t *testing.T, migrated bool) string {
	t.Helper()
	template := ""
	if migrated {
		template = templateDatabase
	}
	_, dsn := create(t, template)
	return dsn
}

func create(t *testing.T, template string) (*db.Pool, string) {
	t.Helper()
	ensure(t)

	name := fmt.Sprintf("yoububl_test_%d", seq.Add(1))
	stmt := `CREATE DATABASE ` + name
	if template != "" {
		stmt += ` TEMPLATE ` + template
	}
	if _, err := adminPool.Exec(context.Background(), stmt); err != nil {
		t.Fatalf("testdb: create %s: %v", name, err)
	}

	dsn, err := withDatabase(adminDSN, name)
	if err != nil {
		t.Fatalf("testdb: %v", err)
	}
	pool, err := db.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("testdb: connect %s: %v", name, err)
	}

	t.Cleanup(func() {
		pool.Close()
		if _, err := adminPool.Exec(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
			t.Logf("testdb: drop %s: %v", name, err)
		}
	})
	return pool, dsn
}

func withDatabase(dsn, name string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("parse dsn: %w", err)
	}
	u.Path = "/" + name
	// A pool of 10 is enough for any test and keeps the total modest.
	q := u.Query()
	q.Set("pool_max_conns", "10")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Cleanup terminates the shared container. Call it from TestMain.
func Cleanup() {
	if adminPool != nil {
		adminPool.Close()
	}
	if container != nil {
		_ = container.Terminate(context.Background())
	}
}
