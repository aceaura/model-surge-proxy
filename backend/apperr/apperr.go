// Package apperr defines domain error codes. Storage and service layers return
// these codes; the HTTP package alone maps them to transport status codes.
package apperr

import "errors"

type Code string

const (
	Unauthorized            Code = "unauthorized"
	NotFound                Code = "not_found"
	AlreadyExists           Code = "already_exists"
	InUse                   Code = "in_use"
	InvalidJSON             Code = "invalid_json"
	InvalidRequest          Code = "invalid_request"
	InvalidConfig           Code = "invalid_config"
	SubscriptionFetchFailed Code = "subscription_fetch_failed"
	KernelUnavailable       Code = "kernel_unavailable"
	StorageError            Code = "storage_error"
)

type Error struct {
	Code    Code
	Message string
	Refs    []string
	cause   error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return string(e.Code) + ": " + e.Message + ": " + e.cause.Error()
	}
	return string(e.Code) + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.cause }

func New(code Code, message string) *Error { return &Error{Code: code, Message: message} }

func Wrap(code Code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, cause: cause}
}

func WithRefs(err error, refs []string) *Error {
	var domain *Error
	if errors.As(err, &domain) {
		clone := *domain
		clone.Refs = append([]string(nil), refs...)
		return &clone
	}
	return &Error{Code: StorageError, Message: "internal error", Refs: append([]string(nil), refs...), cause: err}
}

func CodeOf(err error) Code {
	var domain *Error
	if errors.As(err, &domain) {
		return domain.Code
	}
	return StorageError
}

func Is(err error, code Code) bool { return CodeOf(err) == code }
