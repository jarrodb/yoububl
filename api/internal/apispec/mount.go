package apispec

import (
	"encoding/json"
	"fmt"
	"net/http"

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
		router.Method(op.Method, op.Path, handler(op, opts))
	}
	return nil
}

func handler(op Op, opts MountOptions) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, err := op.run(r.Context())
		if err != nil {
			opts.WriteError(w, r, err)
			return
		}
		writeResult(w, res)
	}
}

func writeResult(w http.ResponseWriter, res *Result) {
	if res.Body == nil {
		w.WriteHeader(res.Status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.Status)
	_ = json.NewEncoder(w).Encode(res.Body)
}
