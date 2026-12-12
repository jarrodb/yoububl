// Command yoububl is the yoububl API binary: `yoububl serve` runs the HTTP
// API, `yoububl work` the job worker, `yoububl migrate` applies schema
// migrations, `yoububl seed` imports a seed bundle, `yoububl openapi` writes
// the OpenAPI document, and `yoububl version` prints build metadata.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/jarrodb/yoububl/api/internal/build"
	"github.com/jarrodb/yoububl/api/internal/config"
	"github.com/jarrodb/yoububl/api/internal/logging"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)

	err := newRoot().ExecuteContext(ctx)
	cancel()
	if err != nil {
		slog.Error("command failed", "error", err)
		os.Exit(1)
	}
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "yoububl",
		Short:         "yoububl: caption comic panels",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			log, err := logging.New(os.Getenv(config.EnvLogLevel))
			if err != nil {
				return err
			}
			log = log.With("version", build.Version())
			slog.SetDefault(log)
			cmd.SetContext(logging.WithLogger(cmd.Context(), log))
			return nil
		},
	}
	root.AddCommand(newServe(), newWork(), newMigrate(), newSeed(), newOpenAPI(), newVersion())
	return root
}
