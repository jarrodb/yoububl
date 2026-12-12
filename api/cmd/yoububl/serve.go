package main

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/spf13/cobra"

	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/config"
	"github.com/jarrodb/yoububl/api/internal/db"
	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/migrations"
	"github.com/jarrodb/yoububl/api/internal/purge"
	"github.com/jarrodb/yoububl/api/internal/server"
	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/storage"
	"github.com/jarrodb/yoububl/api/internal/users"
)

func newServe() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Serve the HTTP API on YOUBUBL_HTTP_ADDR",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			log := logging.FromContext(ctx)

			cfg, err := config.FromEnv()
			if err != nil {
				return err
			}
			if err := errors.Join(cfg.Auth.Require(), cfg.Share.Require(), cfg.Images.Require()); err != nil {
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

			objects, err := storage.New(ctx, cfg.S3)
			if err != nil {
				return err
			}
			keys, err := auth.NewJWKSKeyfunc(ctx, cfg.Auth.Issuer)
			if err != nil {
				return err
			}
			var purger purge.Purger = purge.Logging{Log: log}
			if cfg.Cloudflare.Enabled() {
				purger = purge.NewCloudflare(cfg.Cloudflare.ZoneID, cfg.Cloudflare.APIToken, "", nil)
			} else {
				log.InfoContext(ctx, "no CDN configured: cached copies of hidden memes are not purged", "setting", config.Prefix+"CLOUDFLARE_ZONE_ID")
			}
			h, err := server.New(server.Deps{
				Log: log, DB: pool,
				Sources: sources.New(pool.Pool), Memes: memes.New(pool.Pool), Objects: objects,
				Users:           users.New(pool.Pool),
				Validator:       auth.NewTokenValidator(cfg.Auth.Issuer, cfg.Auth.Audience, keys),
				WasmDir:         cfg.WasmDir,
				WebOrigin:       cfg.Share.WebOrigin,
				PublicURL:       cfg.Share.PublicURL,
				Boards:          memes.New(pool.Pool),
				ImageSigningKey: cfg.Images.SigningKey,
				Purger:          purger,
			})
			if err != nil {
				return err
			}
			var lc net.ListenConfig
			ln, err := lc.Listen(ctx, "tcp", cfg.HTTPAddr)
			if err != nil {
				return fmt.Errorf("listen: %w", err)
			}
			log.InfoContext(ctx, "serving", "addr", ln.Addr().String())
			return server.Serve(ctx, ln, h)
		},
	}
}

// checkSchema refuses to run against a database a newer release migrated.
func checkSchema(ctx context.Context, pool *db.Pool) error {
	sqlDB := pool.Stdlib()
	defer sqlDB.Close() //nolint:errcheck // adapter only; the pool stays open
	return migrations.CheckCurrent(ctx, sqlDB)
}
