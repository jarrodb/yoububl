// Package apispec declares each API operation once. An Op value produces
// the chi route and its entry in the OpenAPI document, so a route cannot
// exist undocumented and a documented operation cannot outlive its route.
//
// The pattern follows mdm's internal/apispec, trimmed to what the API needs
// so far: path and query parameters, a JSON body, JSON and binary results,
// and the bearer scheme as documentation only: the handler demands the
// user (internal/auth). The document model and schema reflection are
// swaggest/openapi-go and swaggest/jsonschema-go.
package apispec

import (
	"context"
	"net/http"

	"github.com/swaggest/jsonschema-go"
)

// Op is one method on one path.
type Op struct {
	ID          string
	Method      string
	Path        string
	Summary     string
	Description string
	Tag         string
	// Returns describes the success response.
	Returns string
	// Responses beyond the success one the binding adds: refusals and errors.
	Responses []Response
	// BlobType is the media type of a Blob result, for the document.
	BlobType string
	// CacheControl is sent on every response of the operation, errors
	// included. For an operation whose answer depends on who asks.
	CacheControl string
	// Bearer documents that the operation takes the bearer token. It does
	// not enforce it: the handler demands the user (auth.RequireUser).
	Bearer bool
	// Anonymous documents, with Bearer, that the operation also answers
	// callers without a token: its security lists no requirement as an
	// alternative to the bearer token.
	Anonymous bool

	// Set by the binding constructors.
	request []any
	body    any
	decode  func(w http.ResponseWriter, r *http.Request) (any, error)
	run     func(ctx context.Context, request any) (*Result, error)
	success Response
}

// Response is one documented response.
type Response struct {
	Status      int
	Description string
	// Body is a sample of the body type (a zero value); nil for none.
	Body        any
	ContentType string
}

// Spec is the API surface: every operation.
type Spec struct {
	Ops []Op
}

// Result is what an operation returns for the writer.
type Result struct {
	Status int
	// Body is written as JSON; nil writes no body.
	Body any
	// Blob, when set, is written instead of Body.
	Blob *Blob
}

// Binary documents a binary response body.
type Binary struct{}

// JSONSchema makes Binary a binary string in the document.
func (Binary) JSONSchema() (jsonschema.Schema, error) {
	var s jsonschema.Schema
	s.AddType(jsonschema.String)
	s.WithFormat("binary")
	return s, nil
}
