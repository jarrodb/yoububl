package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/jarrodb/yoububl/api/internal/config"
	"github.com/jarrodb/yoububl/api/internal/db"
	"github.com/jarrodb/yoububl/api/internal/logging"
)

func newWork() *cobra.Command {
	return &cobra.Command{
		Use:   "work",
		Short: "Run the job worker",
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
			if err := checkSchema(ctx, pool); err != nil {
				return err
			}
			return runWorker(ctx, log)
		},
	}
}

// runWorker is the worker's lifecycle: it returns when ctx is canceled by
// SIGTERM or SIGINT. The jobs table does not exist yet; the claim loop
// replaces the wait below.
func runWorker(ctx context.Context, log *slog.Logger) error {
	log.InfoContext(ctx, "worker idle: no jobs are defined")
	<-ctx.Done()
	log.InfoContext(context.WithoutCancel(ctx), "worker stopped")
	return nil
}
