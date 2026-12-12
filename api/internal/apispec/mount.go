package apispec

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

// MountOptions are what the server supplies to run an operation.
type MountOptions struct {
	// WriteError answers an error returned by an operation.
	WriteError func(w http.ResponseWriter, r *http.Request, err error)
}

// Mount registers every operation on router.
func Mount(router chi.Router, s Spec, opts MountOptions) error {
	for _, op := range s.Ops {
		if op.run == nil {
			return fmt.Errorf("apispec: %s %s has no binding", op.Method, op.Path)
		}
		if err := checkPathParams(op); err != nil {
			return err
		}
		router.Method(op.Method, op.Path, handler(op, opts))
	}
	return nil
}

func handler(op Op, opts MountOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if op.CacheControl != "" {
			w.Header().Set("Cache-Control", op.CacheControl)
		}
		req, err := op.decode(w, r)
		if err != nil {
			opts.WriteError(w, r, err)
			return
		}
		res, err := op.run(r.Context(), req)
		if err != nil {
			opts.WriteError(w, r, err)
			return
		}
		writeResult(w, r, res)
	}
}

func writeResult(w http.ResponseWriter, r *http.Request, res *Result) {
	if b := res.Blob; b != nil {
		defer func() { _ = b.Body.Close() }()
		h := w.Header()
		h.Set("Content-Type", b.ContentType)
		if b.CacheControl != "" {
			h.Set("Cache-Control", b.CacheControl)
		}
		if b.ETag != "" {
			h.Set("ETag", b.ETag)
			if r.Header.Get("If-None-Match") == b.ETag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		if b.Size >= 0 {
			h.Set("Content-Length", strconv.FormatInt(b.Size, 10))
		}
		w.WriteHeader(res.Status)
		_, _ = io.Copy(w, b.Body)
		return
	}
	if res.Body == nil {
		w.WriteHeader(res.Status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.Status)
	_ = json.NewEncoder(w).Encode(res.Body)
}

// checkPathParams refuses an operation whose path placeholders and bound
// path fields differ, so a renamed placeholder fails at startup.
func checkPathParams(op Op) error {
	want := map[string]bool{}
	for _, seg := range strings.Split(op.Path, "/") {
		if name, ok := strings.CutPrefix(seg, "{"); ok {
			want[strings.TrimSuffix(name, "}")] = true
		}
	}
	got := map[string]bool{}
	for _, req := range op.request {
		eachTag(req, "path", func(name string) { got[name] = true })
	}
	for name := range want {
		if !got[name] {
			return fmt.Errorf("apispec: %s: path parameter {%s} is not bound", op.ID, name)
		}
	}
	for name := range got {
		if !want[name] {
			return fmt.Errorf("apispec: %s: bound path field %q is not in %s", op.ID, name, op.Path)
		}
	}
	return nil
}
