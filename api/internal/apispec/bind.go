package apispec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/oapi-codegen/runtime"
)

// BodyParam is the BindError.Param of a request body that could not be decoded.
const BodyParam = "body"

// maxBodyBytes bounds a JSON request body.
const maxBodyBytes = 1 << 20

// BindError is a request whose path or query parameters, or body, could not
// be decoded. The server answers it as a 400 problem.
type BindError struct {
	Param string
	Err   error
}

func (e *BindError) Error() string { return fmt.Sprintf("parameter %s: %v", e.Param, e.Err) }

func (e *BindError) Unwrap() error { return e.Err }

// None marks an absent path or query part in a binding.
type None struct{}

// NoContent is the result type of an operation that answers with no body.
type NoContent struct{}

// Blob is a binary result: an image or a WebAssembly module. The writer
// sets the headers and copies Body, then closes it.
type Blob struct {
	ContentType  string
	Size         int64 // -1 when unknown
	ETag         string
	CacheControl string
	Body         io.ReadCloser
}

// StatusProvider is implemented by a result that picks its own success status:
// an operation that answers 201 for a new thing and 200 for one it already
// had. A zero status keeps the one the operation was bound with.
type StatusProvider interface {
	ResponseStatus() int
}

// Get binds an operation with no parameters. The handler's result R is the
// success body, documented from its type.
func Get[R any](op Op, status int, h func(ctx context.Context) (R, error)) Op {
	return bind(op, status, func(ctx context.Context, _ None, _ None, _ None) (R, error) { return h(ctx) })
}

// Body binds a JSON request body B. Unknown fields are ignored; an empty
// body is a BindError.
func Body[B, R any](op Op, status int, h func(ctx context.Context, b B) (R, error)) Op {
	return bind(op, status, func(ctx context.Context, _ None, _ None, b B) (R, error) { return h(ctx, b) })
}

// PathBody binds path parameters P and a JSON request body B.
func PathBody[P, B, R any](op Op, status int, h func(ctx context.Context, p P, b B) (R, error)) Op {
	return bind(op, status, func(ctx context.Context, p P, _ None, b B) (R, error) { return h(ctx, p, b) })
}

// Query binds query parameters Q (fields tagged query:"name").
func Query[Q, R any](op Op, status int, h func(ctx context.Context, q Q) (R, error)) Op {
	return bind(op, status, func(ctx context.Context, _ None, q Q, _ None) (R, error) { return h(ctx, q) })
}

// Path binds path parameters P (fields tagged path:"name").
func Path[P, R any](op Op, status int, h func(ctx context.Context, p P) (R, error)) Op {
	return bind(op, status, func(ctx context.Context, p P, _ None, _ None) (R, error) { return h(ctx, p) })
}

// PathQuery binds path parameters P and query parameters Q.
func PathQuery[P, Q, R any](op Op, status int, h func(ctx context.Context, p P, q Q) (R, error)) Op {
	return bind(op, status, func(ctx context.Context, p P, q Q, _ None) (R, error) { return h(ctx, p, q) })
}

type request[P, Q, B any] struct {
	path  P
	query Q
	body  B
}

func bind[P, Q, B, R any](op Op, status int, h func(context.Context, P, Q, B) (R, error)) Op {
	var p P
	var q Q
	var b B
	var res R
	for _, v := range []any{p, q} {
		if _, none := v.(None); !none {
			op.request = append(op.request, v)
		}
	}
	if _, none := any(b).(None); !none {
		op.body = b
	}
	_, noContent := any(res).(NoContent)
	_, blob := any(res).(Blob)
	op.success = Response{Status: status, Body: res}
	switch {
	case noContent:
		op.success.Body = nil
	case blob:
		op.success.Body = Binary{}
		op.success.ContentType = op.BlobType
	}
	op.decode = func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req request[P, Q, B]
		if err := bindPath(r, &req.path); err != nil {
			return nil, err
		}
		if err := bindQuery(r, &req.query); err != nil {
			return nil, err
		}
		if op.body != nil {
			if err := bindBody(w, r, &req.body); err != nil {
				return nil, err
			}
		}
		return req, nil
	}
	op.run = func(ctx context.Context, in any) (*Result, error) {
		req, ok := in.(request[P, Q, B])
		if !ok {
			return nil, fmt.Errorf("apispec: %s: unexpected request %T", op.ID, in)
		}
		out, err := h(ctx, req.path, req.query, req.body)
		if err != nil {
			return nil, err
		}
		st := status
		if s, ok := any(out).(StatusProvider); ok && s.ResponseStatus() != 0 {
			st = s.ResponseStatus()
		}
		if noContent {
			return &Result{Status: st}, nil
		}
		if b, ok := any(out).(Blob); ok {
			return &Result{Status: st, Blob: &b}, nil
		}
		return &Result{Status: st, Body: out}, nil
	}
	return op
}

// bindBody decodes the JSON request body into dst, at most maxBodyBytes of it.
func bindBody(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			err = errors.New("the request body is empty")
		}
		return &BindError{Param: BodyParam, Err: err}
	}
	// One JSON value only: trailing data, even whitespace-separated JSON, is refused.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return &BindError{Param: BodyParam, Err: errors.New("the request body holds data after the JSON value")}
	}
	return nil
}

// bindPath fills fields tagged path:"name" from chi's URL parameters.
func bindPath(r *http.Request, dst any) error {
	return eachField(dst, "path", func(name string, field reflect.Value) error {
		raw := chi.URLParam(r, name)
		if err := runtime.BindStyledParameterWithOptions("simple", name, raw, field.Addr().Interface(),
			runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationPath, Explode: false, Required: true,
				ValueIsUnescaped: r.URL.RawPath == ""}); err != nil {
			return &BindError{Param: name, Err: err}
		}
		return nil
	})
}

// bindQuery fills fields tagged query:"name" (form style, exploded). A
// pointer or slice field is optional.
func bindQuery(r *http.Request, dst any) error {
	q := r.URL.Query()
	return eachField(dst, "query", func(name string, field reflect.Value) error {
		required := field.Kind() != reflect.Pointer && field.Kind() != reflect.Slice
		if err := runtime.BindQueryParameterWithOptions("form", true, required, name, q, field.Addr().Interface(),
			runtime.BindQueryParameterOptions{Type: "string"}); err != nil {
			return &BindError{Param: name, Err: err}
		}
		return nil
	})
}

func eachField(dst any, tag string, fn func(name string, field reflect.Value) error) error {
	v := reflect.ValueOf(dst).Elem()
	if v.Kind() != reflect.Struct {
		return nil
	}
	t := v.Type()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get(tag), ",")
		if name == "" || name == "-" {
			continue
		}
		if err := fn(name, v.Field(i)); err != nil {
			return err
		}
	}
	return nil
}

// eachTag calls fn with the name of every field of v's struct type tagged tag.
func eachTag(v any, tag string, fn func(name string)) {
	t := reflect.TypeOf(v)
	if t == nil || t.Kind() != reflect.Struct {
		return
	}
	for i := range t.NumField() {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get(tag), ","); name != "" && name != "-" {
			fn(name)
		}
	}
}
