package serror

import "fmt"

type Kind string

const (
	KindInvalid     Kind = "invalid"
	KindIntegrity   Kind = "integrity"
	KindUnsupported Kind = "unsupported"
	KindUnsafe      Kind = "unsafe"
	KindIO          Kind = "io"
	KindCancelled   Kind = "cancelled"
	KindRecoverable Kind = "recoverable"
)

type Error struct {
	Kind      Kind
	Operation string
	Path      string
	Err       error
}

func (e *Error) Error() string {
	if e.Path != "" {
		return fmt.Sprintf("%s %s %q: %v", e.Kind, e.Operation, e.Path, e.Err)
	}
	return fmt.Sprintf("%s %s: %v", e.Kind, e.Operation, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

func Wrap(kind Kind, operation, path string, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Kind: kind, Operation: operation, Path: path, Err: err}
}
