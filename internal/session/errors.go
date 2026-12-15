package session

import (
	"database/sql"
	"errors"
)

// ErrorCode classifies session failures so HTTP callers can return accurate
// status codes and plain-language messages without leaking storage internals.
type ErrorCode string

const (
	CodeValidation    ErrorCode = "validation"
	CodeNotFound      ErrorCode = "not_found"
	CodeStaleRevision ErrorCode = "stale_revision"
	CodeConflict      ErrorCode = "conflict"
	CodeInternal      ErrorCode = "internal"
)

// Error is a structured session error with a stable code and user-facing message.
type Error struct {
	Code    ErrorCode
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return string(e.Code)
}

func (e *Error) Unwrap() error { return e.Err }

func validationError(msg string) error {
	return &Error{Code: CodeValidation, Message: msg}
}

func staleError(msg string) error {
	return &Error{Code: CodeStaleRevision, Message: msg}
}

func conflictError(msg string) error {
	return &Error{Code: CodeConflict, Message: msg}
}

func notFoundError(msg string, err error) error {
	return &Error{Code: CodeNotFound, Message: msg, Err: err}
}

func wrapCode(code ErrorCode, msg string, err error) error {
	return &Error{Code: code, Message: msg, Err: err}
}

// ClassifyError extracts the structured code and safe user-facing message from err.
func ClassifyError(err error) (ErrorCode, string) {
	if err == nil {
		return "", ""
	}
	var se *Error
	if errors.As(err, &se) {
		return se.Code, se.Error()
	}
	if errors.Is(err, sql.ErrNoRows) {
		return CodeNotFound, "The requested session or record was not found."
	}
	return CodeInternal, "Could not complete the operation. Check laptop status or try again."
}
