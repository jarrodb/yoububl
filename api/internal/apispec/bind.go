package apispec

import "context"

// NoContent is the result type of an operation that answers with no body.
type NoContent struct{}

// Get binds an operation with no parameters and no body. The handler's
// result R is the success body, documented from its type.
func Get[R any](op Op, status int, h func(ctx context.Context) (R, error)) Op {
	var res R
	_, noContent := any(res).(NoContent)
	op.success = Response{Status: status, Body: res}
	if noContent {
		op.success.Body = nil
	}
	op.run = func(ctx context.Context) (*Result, error) {
		out, err := h(ctx)
		if err != nil {
			return nil, err
		}
		if noContent {
			return &Result{Status: status}, nil
		}
		return &Result{Status: status, Body: out}, nil
	}
	return op
}
