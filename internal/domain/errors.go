package domain

import (
	"errors"
	"net/http"
)

// ErrorCode is a stable, safe diagnostic error code exposed at HTTP/log boundaries.
type ErrorCode string

const (
	CodeInvalidRequest  ErrorCode = "invalid_request"
	CodeUnauthorized    ErrorCode = "unauthorized"
	CodePayloadTooLarge ErrorCode = "payload_too_large"
	CodeRateLimited     ErrorCode = "rate_limited"
	CodeCanceled        ErrorCode = "request_canceled"
	CodeUpstreamError   ErrorCode = "upstream_error"
	CodeUpstreamTimeout ErrorCode = "upstream_timeout"
	CodeConfigInvalid   ErrorCode = "config_invalid"
	CodeInternal        ErrorCode = "internal_error"
)

// Error represents a domain-owned coded error that preserves internal causes
// via Unwrap without exposing raw untrusted upstream text in its public message.
type Error struct {
	Code           ErrorCode
	Message        string
	HTTPStatus     int
	UpstreamStatus int
	Cause          error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return string(e.Code)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func NewInvalidRequestError(msg string, cause error) *Error {
	return &Error{
		Code:       CodeInvalidRequest,
		Message:    msg,
		HTTPStatus: http.StatusBadRequest,
		Cause:      cause,
	}
}

func NewUnauthorizedError(msg string) *Error {
	return &Error{
		Code:       CodeUnauthorized,
		Message:    msg,
		HTTPStatus: http.StatusUnauthorized,
	}
}

func NewPayloadTooLargeError(msg string) *Error {
	return &Error{
		Code:       CodePayloadTooLarge,
		Message:    msg,
		HTTPStatus: http.StatusRequestEntityTooLarge,
	}
}

func NewRateLimitedError(msg string, cause error) *Error {
	return &Error{
		Code:       CodeRateLimited,
		Message:    msg,
		HTTPStatus: http.StatusTooManyRequests,
		Cause:      cause,
	}
}

func NewCanceledError(cause error) *Error {
	return &Error{
		Code:       CodeCanceled,
		Message:    "request canceled by client",
		HTTPStatus: 499,
		Cause:      cause,
	}
}

func NewUpstreamTimeoutError(cause error) *Error {
	return &Error{
		Code:       CodeUpstreamTimeout,
		Message:    "upstream request timed out",
		HTTPStatus: http.StatusGatewayTimeout,
		Cause:      cause,
	}
}

func NewUpstreamError(msg string, upstreamStatus int, cause error) *Error {
	status := http.StatusBadGateway
	if upstreamStatus == http.StatusTooManyRequests {
		return &Error{
			Code:           CodeRateLimited,
			Message:        "upstream rate limited request",
			HTTPStatus:     http.StatusTooManyRequests,
			UpstreamStatus: upstreamStatus,
			Cause:          cause,
		}
	}
	return &Error{
		Code:           CodeUpstreamError,
		Message:        msg,
		HTTPStatus:     status,
		UpstreamStatus: upstreamStatus,
		Cause:          cause,
	}
}

func NewConfigInvalidError(msg string, cause error) *Error {
	return &Error{
		Code:       CodeConfigInvalid,
		Message:    msg,
		HTTPStatus: http.StatusInternalServerError,
		Cause:      cause,
	}
}

func NewInternalError(msg string, cause error) *Error {
	return &Error{
		Code:       CodeInternal,
		Message:    msg,
		HTTPStatus: http.StatusInternalServerError,
		Cause:      cause,
	}
}

// AsError extracts a *domain.Error from err, falling back to CodeInternal.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var domErr *Error
	if errors.As(err, &domErr) {
		return domErr
	}
	return NewInternalError("internal server error", err)
}
