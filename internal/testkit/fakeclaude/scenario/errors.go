package scenario

import "fmt"

type validationError struct{ msg string }

func (e *validationError) Error() string { return e.msg }

func errMissing(field string) error {
	return &validationError{msg: fmt.Sprintf("scenario: missing required field %q", field)}
}

func errInvalidOutcome(kind string) error {
	return &validationError{msg: fmt.Sprintf("scenario: invalid outcome.kind %q", kind)}
}

func errEventKind(i int, kind string) error {
	return &validationError{msg: fmt.Sprintf("scenario: events[%d].kind %q is not supported", i, kind)}
}

func errEventField(i int, field string) error {
	return &validationError{msg: fmt.Sprintf("scenario: events[%d] missing required field %q", i, field)}
}
