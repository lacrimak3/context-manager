package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"ctm/internal/core"
)

const (
	CodeNotFound      = "not_found"
	CodeInvalidPath   = "invalid_path"
	CodeConflict      = "conflict"
	CodeWriteBlocked  = "write_blocked"
	CodeSkillConflict = "skill_conflict"
	CodeUnauthorized  = "unauthorized"
	CodeForbidden     = "forbidden"
	CodeFailed        = "failed"
)

var (
	ErrNotFound      = core.ErrNotFound
	ErrInvalidPath   = core.ErrInvalidPath
	ErrConflict      = core.ErrConflict
	ErrWriteBlocked  = core.ErrWriteBlocked
	ErrSkillConflict = core.ErrSkillConflict
	ErrUnauthorized  = errors.New("인증이 필요합니다")
	ErrForbidden     = errors.New("접근 권한이 없습니다")
)

type Error struct {
	Message   string                 `json:"error"`
	Code      string                 `json:"code"`
	Path      string                 `json:"path,omitempty"`
	Conflicts []string               `json:"conflicts,omitempty"`
	Issues    []core.ValidationIssue `json:"issues,omitempty"`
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
		return core.ErrNotFound
	case CodeInvalidPath:
		return core.ErrInvalidPath
	case CodeConflict:
		return core.ErrConflict
	case CodeWriteBlocked:
		return ErrWriteBlocked
	case CodeSkillConflict:
		return ErrSkillConflict
	case CodeUnauthorized:
		return ErrUnauthorized
	case CodeForbidden:
		return ErrForbidden
	default:
		return nil
	}
}

func (e *Error) As(target any) bool {
	if e == nil {
		return false
	}
	switch out := target.(type) {
	case **core.ConflictError:
		if e.Code == CodeConflict {
			*out = &core.ConflictError{
				Message:   e.Message,
				Conflicts: append([]string(nil), e.Conflicts...),
			}
			return true
		}
	case **core.WriteBlockedError:
		if e.Code == CodeWriteBlocked {
			*out = &core.WriteBlockedError{
				Path:   e.Path,
				Issues: append([]core.ValidationIssue(nil), e.Issues...),
			}
			return true
		}
	}
	return false
}

func statusForCode(code string) int {
	switch code {
	case CodeNotFound:
		return http.StatusNotFound
	case CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	case CodeConflict, CodeWriteBlocked, CodeSkillConflict:
		return http.StatusConflict
	case CodeInvalidPath, CodeFailed:
		return http.StatusBadRequest
	default:
		return http.StatusBadRequest
	}
}

func codeForStatus(status int) string {
	switch status {
	case http.StatusNotFound:
		return CodeNotFound
	case http.StatusUnauthorized:
		return CodeUnauthorized
	case http.StatusForbidden:
		return CodeForbidden
	case http.StatusConflict:
		return CodeConflict
	default:
		return CodeFailed
	}
}

func toAPIError(err error) (*Error, int) {
	if err == nil {
		return nil, http.StatusOK
	}
	var ae *Error
	if errors.As(err, &ae) && ae != nil {
		code := ae.Code
		if code == "" {
			code = CodeFailed
		}
		cp := *ae
		cp.Code = code
		if cp.Message == "" {
			cp.Message = err.Error()
		}
		return &cp, statusForCode(code)
	}
	switch {
	case errors.Is(err, ErrUnauthorized):
		return &Error{Code: CodeUnauthorized, Message: err.Error()}, http.StatusUnauthorized
	case errors.Is(err, ErrForbidden):
		return &Error{Code: CodeForbidden, Message: err.Error()}, http.StatusForbidden
	case errors.Is(err, core.ErrNotFound):
		return &Error{Code: CodeNotFound, Message: err.Error()}, http.StatusNotFound
	case errors.Is(err, core.ErrInvalidPath):
		return &Error{Code: CodeInvalidPath, Message: err.Error()}, http.StatusBadRequest
	case errors.Is(err, core.ErrWriteBlocked):
		out := &Error{Code: CodeWriteBlocked, Message: err.Error()}
		var we *core.WriteBlockedError
		if errors.As(err, &we) && we != nil {
			out.Path = we.Path
			if len(we.Issues) > 0 {
				out.Issues = append([]core.ValidationIssue(nil), we.Issues...)
			}
		}
		return out, http.StatusConflict
	case errors.Is(err, core.ErrConflict):
		out := &Error{Code: CodeConflict, Message: err.Error()}
		var ce *core.ConflictError
		if errors.As(err, &ce) && ce != nil && len(ce.Conflicts) > 0 {
			out.Conflicts = append([]string(nil), ce.Conflicts...)
		}
		return out, http.StatusConflict
	case errors.Is(err, core.ErrSkillConflict):
		return &Error{Code: CodeSkillConflict, Message: err.Error()}, http.StatusConflict
	default:
		return &Error{Code: CodeFailed, Message: err.Error()}, http.StatusBadRequest
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	ae, status := toAPIError(err)
	writeJSON(w, status, ae)
}
