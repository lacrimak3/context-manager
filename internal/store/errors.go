package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var errf = fmt.Errorf

var (
	ErrNotFound    = errors.New("대상을 찾을 수 없습니다")
	ErrInvalidPath = errors.New("경로를 확인하세요")
	ErrConflict    = errors.New("다른 곳에서 내용이 바뀌었습니다")
)

type ConflictError struct {
	Message   string
	Conflicts []string
}

func (e *ConflictError) Error() string {
	msg := strings.TrimSpace(e.Message)
	if msg == "" {
		msg = ErrConflict.Error()
	}
	if len(e.Conflicts) == 0 {
		return msg
	}
	return fmt.Sprintf("%s (%s)", msg, strings.Join(e.Conflicts, ", "))
}

func (e *ConflictError) Unwrap() error {
	return ErrConflict
}

type Optional[T any] struct {
	Value T
	Set   bool
}

func Some[T any](v T) Optional[T] {
	return Optional[T]{Value: v, Set: true}
}

func (o Optional[T]) Get() (T, bool) {
	return o.Value, o.Set
}

func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*o = Optional[T]{}
		return nil
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	o.Value = v
	o.Set = true
	return nil
}
