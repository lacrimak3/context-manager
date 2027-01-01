package protocol

import (
	"errors"
	"strings"
)

const (
	CodeNotFound      = "not_found"
	CodeInvalidPath   = "invalid_path"
	CodeConflict      = "conflict"
	CodeWriteBlocked  = "write_blocked"
	CodeSkillConflict = "skill_conflict"
	CodeUnauthorized  = "unauthorized"
	CodeForbidden     = "forbidden"
	CodeUnavailable   = "unavailable"
	CodeFailed        = "failed"
)

var (
	ErrNotFound      = errors.New("찾을 수 없습니다")
	ErrInvalidPath   = errors.New("경로가 올바르지 않습니다")
	ErrConflict      = errors.New("충돌이 발생했습니다")
	ErrWriteBlocked  = errors.New("플러그인 검사에서 저장이 차단되었습니다")
	ErrSkillConflict = errors.New("같은 이름의 항목이 이미 있어 켜지 못했습니다")
	ErrUnauthorized  = errors.New("인증이 필요합니다")
	ErrForbidden     = errors.New("권한이 없습니다")
	ErrUnavailable   = errors.New("기기가 오프라인 상태입니다")
)

type Error struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Path      string            `json:"path,omitempty"`
	Conflicts []string          `json:"conflicts,omitempty"`
	Issues    []ValidationIssue `json:"issues,omitempty"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	switch e.Code {
	case CodeNotFound:
		return ErrNotFound
	case CodeInvalidPath:
		return ErrInvalidPath
	case CodeConflict:
		return ErrConflict
	case CodeWriteBlocked:
		return ErrWriteBlocked
	case CodeSkillConflict:
		return ErrSkillConflict
	case CodeUnauthorized:
		return ErrUnauthorized
	case CodeForbidden:
		return ErrForbidden
	case CodeUnavailable:
		return ErrUnavailable
	default:
		return nil
	}
}

func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var pe *Error
	if errors.As(err, &pe) && pe.Code != "" {
		return pe.Code
	}
	switch {
	case errors.Is(err, ErrNotFound):
		return CodeNotFound
	case errors.Is(err, ErrInvalidPath):
		return CodeInvalidPath
	case errors.Is(err, ErrConflict):
		return CodeConflict
	case errors.Is(err, ErrWriteBlocked):
		return CodeWriteBlocked
	case errors.Is(err, ErrSkillConflict):
		return CodeSkillConflict
	case errors.Is(err, ErrUnauthorized):
		return CodeUnauthorized
	case errors.Is(err, ErrForbidden):
		return CodeForbidden
	case errors.Is(err, ErrUnavailable):
		return CodeUnavailable
	default:
		return CodeFailed
	}
}

func WrapError(err error) *Error {
	if err == nil {
		return nil
	}
	var pe *Error
	if errors.As(err, &pe) {
		return pe
	}
	return &Error{
		Code:    ErrorCode(err),
		Message: strings.TrimSpace(err.Error()),
	}
}
