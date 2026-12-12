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
	// Area is set with text_overflow: the 0-based index of the bubble whose
	// text does not fit, source areas first and then added bubbles.
	Area *int `json:"area,omitempty" description:"With text_overflow: the 0-based index of the bubble whose text does not fit, over the panel's balloons first and then the added bubbles."`

	// State is set with stale: what the target is in now.
	State string `json:"state,omitempty" description:"With stale: the state the target is in now, such as hidden or pending."`

	// Header is sent with the response (Retry-After); not part of the body.
	Header http.Header `json:"-"`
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

// Unauthorized is the 401 for a request that needs a signed-in user and has
// none, or whose token is not valid.
func Unauthorized() *Problem {
	return New(http.StatusUnauthorized, "unauthorized", "Unauthorized", "The request's access token is missing or invalid.")
}

// Forbidden is the 403 for a signed-in user who may not do this.
func Forbidden(code, detail string) *Problem {
	return New(http.StatusForbidden, code, "Forbidden", detail)
}

// Unprocessable is the 422 for a body that decodes but breaks a rule.
func Unprocessable(code, detail string) *Problem {
	return New(http.StatusUnprocessableEntity, code, "Unprocessable Content", detail)
}

// TooManyRequests is the 429 for a caller over a limit.
func TooManyRequests(code, detail string) *Problem {
	return New(http.StatusTooManyRequests, code, "Too Many Requests", detail)
}

// Conflict is the 409 for a request the current state refuses.
func Conflict(code, detail string) *Problem {
	return New(http.StatusConflict, code, "Conflict", detail)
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

// WithHeader returns a copy of p that sends the header with the response.
func (p *Problem) WithHeader(key, value string) *Problem {
	q := *p
	q.Header = p.Header.Clone()
	if q.Header == nil {
		q.Header = http.Header{}
	}
	q.Header.Set(key, value)
	return &q
}

// WithState returns a copy of p with State set.
func (p *Problem) WithState(state string) *Problem {
	q := *p
	q.State = state
	return &q
}

// WithArea returns a copy of p with Area set.
func (p *Problem) WithArea(i int) *Problem {
	q := *p
	q.Area = &i
	return &q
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

// BearerChallenge is the WWW-Authenticate value of a 401 (RFC 6750).
const BearerChallenge = `Bearer realm="yoububl"` //nolint:gosec // an RFC 6750 header value, not a credential

// Write serializes p with p.Status as the HTTP status. A 401 carries a
// Bearer challenge unless the caller already set one.
func Write(w http.ResponseWriter, p *Problem) {
	if p.Status == http.StatusUnauthorized && w.Header().Get("WWW-Authenticate") == "" {
		w.Header().Set("WWW-Authenticate", BearerChallenge)
	}
	for k, v := range p.Header {
		w.Header()[k] = v
	}
	w.Header().Set("Content-Type", ContentType)
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}
