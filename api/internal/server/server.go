// Package server builds the HTTP handler and runs it.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/purge"
	"github.com/jarrodb/yoububl/api/internal/wordfilter"
)

const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 60 * time.Second
	idleTimeout       = 120 * time.Second
	shutdownTimeout   = 25 * time.Second
)

// Pinger reports whether a dependency answers. *db.Pool satisfies it.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Deps is what the handler needs from the process.
type Deps struct {
	Log *slog.Logger
	// DB backs /readyz.
	DB      Pinger
	Sources SourceStore
	Memes   MemeStore
	Boards  BoardStore
	Objects ObjectStore
	Users   UserStore
	// Validator checks bearer tokens. Nil serves every request anonymously;
	// set it with Users.
	Validator auth.Validator
	// WasmDir holds render.wasm and wasm_exec.js; empty serves neither.
	WasmDir string
	// WebOrigin is where the share page (/m/{id}) fetches the web app's
	// index.html from; PublicURL is the site's public origin, the base of
	// the Open Graph URLs. Both empty serve no share page.
	WebOrigin string
	PublicURL string
	// HTTPClient fetches index.html; nil uses a client with a short timeout.
	HTTPClient *http.Client
	// ImageSigningKey signs the image URLs of board memes; at least 32 bytes,
	// the same on every replica. Required with Memes.
	ImageSigningKey []byte
	// Clock is the time signed URLs follow; nil is the wall clock.
	Clock func() time.Time
	// Purger drops a hidden meme's URLs from the CDN's cache; nil purges
	// nothing.
	Purger purge.Purger
	// WordFilter refuses submissions to Funnies; nil is the shipped list.
	WordFilter *wordfilter.Filter
	// RenderBudget is how many saves may render at once in this process;
	// zero is DefaultRenderBudget.
	RenderBudget int
}

// New builds the handler: every operation of the spec behind the request id,
// panic recovery and request logging middlewares.
func New(d Deps) (http.Handler, error) {
	r := chi.NewRouter()
	r.Use(chimw.RequestID)
	r.Use(recoverer(d.Log))
	r.Use(requestLogger(d.Log))

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		problem.Write(w, problem.NotFound().WithInstance(instance(r.Context())))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		problem.Write(w, problem.MethodNotAllowed().WithInstance(instance(r.Context())))
	})

	if d.Memes != nil && (d.Boards == nil || len(d.ImageSigningKey) < minSigningKey) {
		return nil, fmt.Errorf("server: Memes needs Boards and an ImageSigningKey of at least %d bytes", minSigningKey)
	}
	now := d.Clock
	if now == nil {
		now = time.Now
	}
	filter := d.WordFilter
	if filter == nil {
		filter = wordfilter.Default()
	}
	h := &handlers{
		filter: filter, purger: d.Purger,
		log: d.Log, db: d.DB, sources: d.Sources, memes: d.Memes, boards: d.Boards, objects: d.Objects, users: d.Users, wasmDir: d.WasmDir,
		signer: imageSigner{key: d.ImageSigningKey, now: now}, publicURL: d.PublicURL,
		saves: newSaveLimits(d.RenderBudget), prepared: newPreparedCache(), resizes: make(chan struct{}, resizeBudget),
	}
	opts := apispec.MountOptions{WriteError: writeError(d.Log)}

	// The API reads the bearer token; the probes do not. A request without
	// a token is anonymous; one with a bad token is a 401 on any route.
	probes, api := splitSpec(h.spec())
	if err := apispec.Mount(r, probes, opts); err != nil {
		return nil, err
	}
	var mountErr error
	r.Group(func(g chi.Router) {
		switch {
		case d.Validator != nil && d.Users != nil:
			g.Use(auth.Middleware(d.Log, d.Validator, auth.NewResolver(d.Users)))
		case d.Validator != nil || d.Users != nil:
			mountErr = errors.New("server: Validator and Users go together")
		}
		g.Use(keepRawQuery)
		if mountErr == nil {
			mountErr = apispec.Mount(g, api, opts)
		}
	})
	if mountErr != nil {
		return nil, mountErr
	}
	if d.WebOrigin != "" {
		if d.PublicURL == "" || d.Memes == nil {
			return nil, errors.New("server: WebOrigin goes with PublicURL and Memes")
		}
		sp := newSharePage(d, h.memes)
		r.Get(sharePath, sp.serve)
		r.Head(sharePath, sp.serve)
	}
	return r, nil
}

type rawQueryKey struct{}

// keepRawQuery puts the request's query string, as it was sent, in the
// context: a handler decides the cache lifetime of an image by it.
func keepRawQuery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), rawQueryKey{}, r.URL.RawQuery)))
	})
}

func rawQueryOf(ctx context.Context) string {
	s, _ := ctx.Value(rawQueryKey{}).(string)
	return s
}

// apiPrefix is where the versioned API lives.
const apiPrefix = "/api/v1/"

// splitSpec separates the operations under apiPrefix from the rest (the
// probes).
func splitSpec(s apispec.Spec) (probes, api apispec.Spec) {
	for _, op := range s.Ops {
		if strings.HasPrefix(op.Path, apiPrefix) {
			api.Ops = append(api.Ops, op)
		} else {
			probes.Ops = append(probes.Ops, op)
		}
	}
	return probes, api
}

func instance(ctx context.Context) string {
	return problem.Instance(chimw.GetReqID(ctx))
}

// writeError answers an operation's error: a *problem.Problem as it is,
// anything else as a generic 500 with the cause logged.
func writeError(log *slog.Logger) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		var p *problem.Problem
		var be *apispec.BindError
		if errors.As(err, &be) {
			if be.Param == apispec.BodyParam {
				p = problem.BadRequest("The request body is not valid.")
			} else {
				p = problem.BadRequest(fmt.Sprintf("The %s parameter is not valid.", be.Param))
			}
		}
		if p == nil && !errors.As(err, &p) {
			log.ErrorContext(r.Context(), "request failed", "error", err, "request_id", chimw.GetReqID(r.Context()))
			p = problem.Internal()
		}
		problem.Write(w, p.WithInstance(instance(r.Context())))
	}
}

// requestLogger logs each request once it is served. Probes that succeed
// are not logged: they arrive every few seconds.
func requestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			if ww.Status() < http.StatusBadRequest && (r.URL.Path == healthPath || r.URL.Path == readyPath) {
				return
			}
			log.InfoContext(r.Context(), "request",
				"method", r.Method,
				"path", loggedPath(r.URL.Path),
				"status", ww.Status(),
				"duration_ms", time.Since(start).Milliseconds(),
				"request_id", chimw.GetReqID(r.Context()),
			)
		})
	}
}

// invitesPrefix is where an invite token travels in a path.
const invitesPrefix = apiPrefix + "invites/"

// loggedPath is the path as the access log writes it. An invite token is a
// credential until it expires or is revoked, so it never reaches a log:
// /api/v1/invites/{token}/join is logged as /api/v1/invites/[redacted]/join.
func loggedPath(path string) string {
	rest, ok := strings.CutPrefix(path, invitesPrefix)
	if !ok {
		return path
	}
	_, tail, _ := strings.Cut(rest, "/")
	if tail == "" && !strings.Contains(rest, "/") {
		return invitesPrefix + "[redacted]"
	}
	return invitesPrefix + "[redacted]/" + tail
}

func recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func(ctx context.Context) {
				rec := recover()
				if rec == nil {
					return
				}
				if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(rec)
				}
				log.ErrorContext(ctx, "panic recovered", "panic", fmt.Sprint(rec), "request_id", chimw.GetReqID(ctx))
				problem.Write(w, problem.Internal().WithInstance(instance(ctx)))
			}(r.Context())
			next.ServeHTTP(w, r)
		})
	}
}

// Serve serves h on ln until ctx is canceled or the listener fails, then
// drains in-flight requests for up to shutdownTimeout. Request contexts are
// not tied to ctx, so draining does not cancel them.
func Serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()

	select {
	case err := <-failed:
		return fmt.Errorf("serve %s: %w", ln.Addr(), err)
	case <-ctx.Done():
	}

	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-failed; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve %s: %w", ln.Addr(), err)
	}
	return nil
}
