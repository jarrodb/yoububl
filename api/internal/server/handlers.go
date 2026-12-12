package server

import (
	"context"
	"log/slog"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/build"
	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/purge"
	"github.com/jarrodb/yoububl/api/internal/render"
	"github.com/jarrodb/yoububl/api/internal/wordfilter"
)

// pingTimeout bounds the readiness probe, so a stalled database reads as
// not ready before the kubelet's own probe timeout.
const pingTimeout = 2 * time.Second

type handlers struct {
	log     *slog.Logger
	db      Pinger
	sources SourceStore
	memes   MemeStore
	boards  BoardStore
	objects ObjectStore
	users   UserStore
	wasmDir string

	filter    *wordfilter.Filter
	purger    purge.Purger
	signer    imageSigner
	publicURL string

	saves    *saveLimits
	prepared *preparedCache
	// widths makes each JPEG width of a meme once at a time; resizes holds
	// a token for each resize running in this process.
	widths  singleflight.Group
	resizes chan struct{}
}

// Version is the running build.
type Version struct {
	Version string `json:"version" required:"true" description:"The release, or dev for a local build."`
	Commit  string `json:"commit" required:"true" description:"The VCS commit the binary was built from."`
	Render  string `json:"render" required:"true" description:"The render package version: it changes whenever the pixels a meme renders to change."`
}

func (h *handlers) healthz(context.Context) (apispec.NoContent, error) {
	return apispec.NoContent{}, nil
}

func (h *handlers) readyz(ctx context.Context) (apispec.NoContent, error) {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := h.db.Ping(ctx); err != nil {
		h.log.WarnContext(ctx, "not ready", "error", err)
		return apispec.NoContent{}, problem.Unavailable("not_ready", "The database does not answer.")
	}
	return apispec.NoContent{}, nil
}

func (h *handlers) getVersion(context.Context) (Version, error) {
	return Version{Version: build.Version(), Commit: build.Commit(), Render: render.Version}, nil
}
