// Package problem implements RFC 9457 problem details, served as
// application/problem+json.
package problem

import (
	"encoding/json"
	"net/http"
)

// ContentType is the media type every Problem response is served with.
const ContentType = "application/problem+json"

// FieldError describes one field-level validation failure.
type FieldError struct {
	Field  string `json:"field" required:"true"`
	Detail string `json:"detail" required:"true"`
}

// Problem is an RFC 9457 problem detail. Detail never carries tokens, SQL,
// or upstream internals.
type Problem struct {
	_        struct{}     `description:"RFC 9457 problem detail."`
	Type     string       `json:"type" required:"true"`
	Title    string       `json:"title" required:"true"`
	Status   int          `json:"status" required:"true"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty" description:"urn:request:<id>, the request's id; quote it when reporting a problem."`
	Code     string       `json:"code,omitempty" description:"Names the problem; branch on it, not on status or title."`
	Errors   []FieldError `json:"errors,omitempty"`
}

// Error lets a Problem travel as an error until it is written.
func (p *Problem) Error() string {
	return p.Title
}

// New builds a Problem with type "about:blank".
func New(status int, code, title, detail string) *Problem {
	return &Problem{
		Type:   "about:blank",
		Title:  title,
		Status: status,
		Detail: detail,
		Code:   code,
	}
}

// WithInstance returns a copy of p with Instance set.
func (p *Problem) WithInstance(instance string) *Problem {
	q := *p
	q.Instance = instance
	return &q
}

// WithErrors returns a copy of p with field errors attached.
func (p *Problem) WithErrors(errs ...FieldError) *Problem {
	q := *p
	q.Errors = errs
	return &q
}

// BadRequest is the 400 for a body or parameter that cannot be decoded.
func BadRequest(detail string) *Problem {
	return New(http.StatusBadRequest, "bad_request", "Bad Request", detail)
}

// NotFound is the 404 for a path no route serves.
func NotFound() *Problem {
	return New(http.StatusNotFound, "not_found", "Not Found", "The requested resource could not be found.")
}

// MethodNotAllowed is the 405 for a path matched by route but not method.
func MethodNotAllowed() *Problem {
	return New(http.StatusMethodNotAllowed, "method_not_allowed", "Method Not Allowed", "The requested method is not allowed for this resource.")
}

// Unavailable is the 503 for a dependency the request needs being down.
func Unavailable(code, detail string) *Problem {
	return New(http.StatusServiceUnavailable, code, "Service Unavailable", detail)
}

// Internal is the 500 for unexpected failures. Detail stays generic.
func Internal() *Problem {
	return New(http.StatusInternalServerError, "internal_error", "Internal Server Error", "An unexpected error occurred.")
}

// Instance builds Problem.Instance from a request ID.
func Instance(requestID string) string {
	if requestID == "" {
		return ""
	}
	return "urn:request:" + requestID
}

// Write serializes p with p.Status as the HTTP status.
func Write(w http.ResponseWriter, p *Problem) {
	w.Header().Set("Content-Type", ContentType)
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}
