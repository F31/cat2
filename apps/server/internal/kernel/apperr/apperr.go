// Package apperr 统一应用错误：业务码、HTTP 状态、安全文案与内部原因分离。
package apperr

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Error 业务错误。Message 可安全返回给客户端，Err 只用于日志/链式判断。
type Error struct {
	Code    int
	Status  int
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Err }

func New(status, code int, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func Wrap(err error, status, code int, message string) *Error {
	return &Error{Status: status, Code: code, Message: message, Err: err}
}

func BadRequest(code int, message string) *Error {
	return New(http.StatusBadRequest, code, message)
}

func Unauthorized(code int, message string) *Error {
	return New(http.StatusUnauthorized, code, message)
}

func Forbidden(code int, message string) *Error {
	return New(http.StatusForbidden, code, message)
}

func NotFound(code int, message string) *Error {
	return New(http.StatusNotFound, code, message)
}

func Conflict(code int, message string) *Error {
	return New(http.StatusConflict, code, message)
}

func TooManyRequests(code int, message string) *Error {
	return New(http.StatusTooManyRequests, code, message)
}

func Internal(err error) *Error {
	return Wrap(err, http.StatusInternalServerError, 9, "服务错误")
}

// Write 输出统一错误信封；未知错误不泄露内部原因。
func Write(w http.ResponseWriter, err error) {
	e := &Error{}
	if !errors.As(err, &e) || e == nil {
		e = Internal(err)
	}
	if e.Status == 0 {
		e.Status = http.StatusInternalServerError
	}
	if e.Message == "" {
		e.Message = "服务错误"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": e.Code, "message": e.Message})
}
