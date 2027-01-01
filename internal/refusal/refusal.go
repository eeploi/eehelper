// Package refusal is the error of a call refused before it changed anything.
// A command's own package refuses with it, without importing cli.
package refusal

import (
	"errors"
	"fmt"
)

// Error is a refusal: main gives it exit 64 (D-4).
type Error struct{ Reason string }

func (e *Error) Error() string { return e.Reason }

// New makes a refusal, its reason formatted like fmt.Sprintf.
func New(format string, a ...any) *Error {
	return &Error{fmt.Sprintf(format, a...)}
}

// Of makes err a refusal with err's text. nil stays nil, and a refusal
// stays as it is.
func Of(err error) error {
	if err == nil || Is(err) {
		return err
	}
	return &Error{err.Error()}
}

// Is reports whether err is a refusal.
func Is(err error) bool {
	var r *Error
	return errors.As(err, &r)
}
