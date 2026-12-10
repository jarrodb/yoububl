// Package apispec declares each API operation once. An Op value produces
// the chi route and its entry in the OpenAPI document, so a route cannot
// exist undocumented and a documented operation cannot outlive its route.
//
// The pattern follows mdm's internal/apispec, trimmed to what the API needs
// so far: operations without parameters or a body, and no authorization
// policy. Path, query and body binders and the security schemes arrive with
// the first operation that needs them. The document model and schema
// reflection are swaggest/openapi-go and swaggest/jsonschema-go.
package apispec

import "context"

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

	// Set by the binding constructors.
	run     func(ctx context.Context) (*Result, error)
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
}
