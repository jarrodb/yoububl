package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jarrodb/yoububl/api/internal/config"
	"github.com/jarrodb/yoububl/api/internal/db"
	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/migrations"
)

func newMigrate() *cobra.Command {
	return &cobra.Command{
		Use:   "migrate",
		Short: "Apply pending schema migrations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			log := logging.FromContext(ctx)

			cfg, err := config.FromEnv()
			if err != nil {
				return err
			}
			pool, err := db.New(ctx, cfg.DatabaseURL)
			if err != nil {
				return fmt.Errorf("connect to database: %w", err)
			}
			defer pool.Close()

			sqlDB := pool.Stdlib()
			defer sqlDB.Close() //nolint:errcheck // adapter only; the pool is closed above
			n, err := migrations.Up(ctx, sqlDB)
			if err != nil {
				return err
			}
			log.InfoContext(ctx, "migrations applied", "count", n)
			return nil
		},
	}
}
