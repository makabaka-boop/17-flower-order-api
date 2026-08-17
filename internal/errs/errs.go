// Package errs defines the unified application error type used across the
// service and HTTP layers. Every business/validation error is an *Error with a
// stable machine-readable code and an HTTP status.
package errs

import "errors"

type Code string

const (
	CodeInvalidArgument    Code = "INVALID_ARGUMENT"
	CodeNotFound           Code = "NOT_FOUND"
	CodeConflict           Code = "CONFLICT"
	CodeFailedPrecondition Code = "FAILED_PRECONDITION"
	CodeInternal           Code = "INTERNAL"
)

type Error struct {
	Code    Code
	Status  int
	Message string
	Details any
}

func (e *Error) Error() string { return e.Message }

func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// Is reports whether err carries the given code (unwrap-aware).
func Is(err error, code Code) bool {
	if e := As(err); e != nil {
		return e.Code == code
	}
	return false
}

func newErr(code Code, status int, msg string) *Error {
	return &Error{Code: code, Status: status, Message: msg}
}

func InvalidArgument(msg string) *Error    { return newErr(CodeInvalidArgument, 400, msg) }
func NotFound(msg string) *Error           { return newErr(CodeNotFound, 404, msg) }
func Conflict(msg string) *Error           { return newErr(CodeConflict, 409, msg) }
func FailedPrecondition(msg string) *Error { return newErr(CodeFailedPrecondition, 422, msg) }
func Internal(msg string) *Error           { return newErr(CodeInternal, 500, msg) }
