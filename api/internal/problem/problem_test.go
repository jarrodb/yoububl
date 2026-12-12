package problem_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/problem"
)

func TestWrite(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		p        *problem.Problem
		wantCode string
	}{
		{name: "not found", p: problem.NotFound(), wantCode: "not_found"},
		{name: "method not allowed", p: problem.MethodNotAllowed(), wantCode: "method_not_allowed"},
		{name: "internal", p: problem.Internal(), wantCode: "internal_error"},
		{name: "unavailable", p: problem.Unavailable("not_ready", "db"), wantCode: "not_ready"},
		{name: "bad request", p: problem.BadRequest("x"), wantCode: "bad_request"},
		{name: "unauthorized", p: problem.Unauthorized(), wantCode: "unauthorized"},
		{name: "forbidden", p: problem.Forbidden("suspended", "x"), wantCode: "suspended"},
		{name: "conflict", p: problem.Conflict("handle_taken", "x"), wantCode: "handle_taken"},
		{name: "unprocessable", p: problem.Unprocessable("empty", "x"), wantCode: "empty"},
		{name: "too many requests", p: problem.TooManyRequests("save_quota", "x"), wantCode: "save_quota"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			problem.Write(rec, tt.p.WithInstance(problem.Instance("abc")))

			assert.Equal(t, tt.p.Status, rec.Code)
			assert.Equal(t, problem.ContentType, rec.Header().Get("Content-Type"))
			var got problem.Problem
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			assert.Equal(t, tt.wantCode, got.Code)
			assert.Equal(t, tt.p.Status, got.Status)
			assert.Equal(t, "urn:request:abc", got.Instance)
		})
	}
}

func TestInstanceEmpty(t *testing.T) {
	t.Parallel()
	assert.Empty(t, problem.Instance(""))
}

func TestWithCopies(t *testing.T) {
	t.Parallel()
	base := problem.New(http.StatusTeapot, "teapot", "Teapot", "")
	withErrs := base.WithErrors(problem.FieldError{Field: "a", Detail: "b"})
	assert.Empty(t, base.Errors, "the receiver is not mutated")
	assert.Len(t, withErrs.Errors, 1)
}

func TestWriteChallenge(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	problem.Write(rec, problem.Unauthorized())
	assert.Equal(t, problem.BearerChallenge, rec.Header().Get("WWW-Authenticate"))

	rec = httptest.NewRecorder()
	rec.Header().Set("WWW-Authenticate", "custom")
	problem.Write(rec, problem.Unauthorized())
	assert.Equal(t, "custom", rec.Header().Get("WWW-Authenticate"), "a challenge the caller set stays")

	rec = httptest.NewRecorder()
	problem.Write(rec, problem.NotFound())
	assert.Empty(t, rec.Header().Get("WWW-Authenticate"))
}

func TestWriteHeaderAndArea(t *testing.T) {
	t.Parallel()

	base := problem.Unavailable("busy", "x")
	p := base.WithHeader("Retry-After", "2").WithArea(3)
	assert.Nil(t, base.Header, "the receiver is not mutated")
	assert.Nil(t, base.Area)

	rec := httptest.NewRecorder()
	problem.Write(rec, p)
	assert.Equal(t, "2", rec.Header().Get("Retry-After"))
	assert.Equal(t, problem.ContentType, rec.Header().Get("Content-Type"))
	var raw map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
	assert.InDelta(t, 3, raw["area"], 0)
	assert.NotContains(t, raw, "Header", "headers are not part of the body")

	rec = httptest.NewRecorder()
	problem.Write(rec, problem.NotFound())
	var plain map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &plain))
	assert.NotContains(t, plain, "area")
}
