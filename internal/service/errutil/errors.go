package errutil

import (
	"database/sql"
	"errors"
	"fmt"
)

// ReplaceNotFound maps missing rows (including wrapped pgx.ErrNoRows) without masking other failures.
func ReplaceNotFound(err, replacement error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return replacement
	}
	return err
}

// IgnoreNotFound returns nil if err is pgx.ErrNoRows, otherwise returns err.
// This is useful for queries where "not found" should be treated as a non-error case.
func IgnoreNotFound(err error) error {
	return ReplaceNotFound(err, nil)
}

// DuplicateError creates a slice of the same error repeated size times.
// This is useful for dataloader methods that need to return one error per requested ID.
func DuplicateError(err error, size int) []error {
	errs := make([]error, size)
	for i := range errs {
		errs[i] = err
	}
	return errs
}

// publicError marks a message that can be displayed to clients.
type publicError struct{ error }

func (e *publicError) Unwrap() error { return e.error }

func Public(message string) error { return &publicError{errors.New(message)} }

// Publicf must only format values safe for the caller to see.
func Publicf(format string, args ...any) error { return &publicError{fmt.Errorf(format, args...)} }

// PublicMessage excludes any context added by callers wrapping a public error.
func PublicMessage(err error) (string, bool) {
	if e, ok := errors.AsType[*publicError](err); ok {
		return e.Error(), true
	}
	return "", false
}
