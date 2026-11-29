package domain

import (
	"errors"
	"fmt"
)

// Sentinel errors identify the coarse failure class a caller can branch on with
// errors.Is while still receiving an HTTP-mappable *DomainError.
var (
	// ErrNotFound means the row is missing or belongs to another tenant. The two
	// cases are deliberately indistinguishable to prevent cross-tenant probing.
	ErrNotFound = errors.New("exploration: resource not found")
	// ErrStateConflict means a CAS transition lost the race or the row was in an
	// unexpected state.
	ErrStateConflict = errors.New("exploration: state conflict")
	// ErrBudgetExhausted means the run has spent its guardrailed budget.
	ErrBudgetExhausted = errors.New("exploration: budget exhausted")
	// ErrDuplicate means a unique key already exists for this tenant.
	ErrDuplicate = errors.New("exploration: duplicate resource")
	// ErrPermanent marks an error that must not be retried by a queue worker.
	ErrPermanent = errors.New("exploration: permanent error")
	// ErrValidation is the base class for malformed input.
	ErrValidation = errors.New("exploration: validation error")
)

// DomainError is a typed error carrying the HTTP status the API layer renders,
// a stable machine code and an optional wrapped sentinel. Handlers map it through
// errors.As instead of pattern-matching messages.
type DomainError struct {
	Status  int
	Code    string
	Message string
	Err     error
}

// Error implements error.
func (e *DomainError) Error() string {
	if e.Err != nil && e.Message != "" {
		return e.Message + ": " + e.Err.Error()
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "exploration domain error"
}

// Unwrap exposes the wrapped sentinel so errors.Is keeps working.
func (e *DomainError) Unwrap() error { return e.Err }

// HTTPStatus returns the status code the REST layer should emit.
func (e *DomainError) HTTPStatus() int { return e.Status }

// InvalidInput builds a 400 validation error.
func InvalidInput(message string) *DomainError {
	return &DomainError{Status: 400, Code: "invalid_input", Message: message, Err: ErrValidation}
}

// Unauthorized builds a 401 error.
func Unauthorized(message string) *DomainError {
	return &DomainError{Status: 401, Code: "unauthorized", Message: message}
}

// Forbidden builds a 403 error.
func Forbidden(message string) *DomainError {
	return &DomainError{Status: 403, Code: "forbidden", Message: message}
}

// NotFoundError builds a 404 error that also satisfies errors.Is(err, ErrNotFound).
func NotFoundError(resource string) *DomainError {
	return &DomainError{Status: 404, Code: "not_found", Message: resource + " not found", Err: ErrNotFound}
}

// StateConflict builds a 409 error that also satisfies errors.Is(err, ErrStateConflict).
func StateConflict(message string) *DomainError {
	return &DomainError{Status: 409, Code: "state_conflict", Message: message, Err: ErrStateConflict}
}

// BudgetExhausted builds a 409 error that also satisfies errors.Is(err, ErrBudgetExhausted).
func BudgetExhausted(message string) *DomainError {
	return &DomainError{Status: 409, Code: "budget_exhausted", Message: message, Err: ErrBudgetExhausted}
}

// DuplicateError builds a 409 error that also satisfies errors.Is(err, ErrDuplicate).
func DuplicateError(message string) *DomainError {
	return &DomainError{Status: 409, Code: "duplicate", Message: message, Err: ErrDuplicate}
}

// ServiceUnavailable builds a 503 error for a database outage.
func ServiceUnavailable(message string) *DomainError {
	return &DomainError{Status: 503, Code: "unavailable", Message: message}
}

// PermanentError forces a queue worker to treat an error as non-retryable.
type PermanentError struct{ Err error }

// Error implements error.
func (e *PermanentError) Error() string {
	if e.Err == nil {
		return ErrPermanent.Error()
	}
	return e.Err.Error()
}

// Unwrap exposes the cause.
func (e *PermanentError) Unwrap() error { return e.Err }

// Is matches the ErrPermanent sentinel.
func (e *PermanentError) Is(target error) bool { return target == ErrPermanent }

// Permanent wraps err so IsPermanentError reports true.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &PermanentError{Err: err}
}

// IsPermanentError reports whether err must not be retried. Domain 4xx errors are
// permanent except the transient 408/425/429 families; everything else retries.
func IsPermanentError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrPermanent) {
		return true
	}
	var de *DomainError
	if errors.As(err, &de) {
		switch de.Status {
		case 408, 425, 429:
			return false
		}
		return de.Status >= 400 && de.Status < 500
	}
	return false
}

// IsNotFound reports whether err is the not-found class.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

// IsStateConflict reports whether err is the CAS conflict class.
func IsStateConflict(err error) bool { return errors.Is(err, ErrStateConflict) }

// IsBudgetExhausted reports whether err is the budget-exhausted class.
func IsBudgetExhausted(err error) bool { return errors.Is(err, ErrBudgetExhausted) }

// wrapDB converts a raw driver error into a 503 DomainError while preserving the
// cause for logs. Use it wherever a MySQL call can fail hard.
func wrapDB(err error) error {
	if err == nil {
		return nil
	}
	var de *DomainError
	if errors.As(err, &de) {
		return err
	}
	return &DomainError{Status: 503, Code: "unavailable", Message: fmt.Sprintf("database error: %v", err), Err: err}
}
