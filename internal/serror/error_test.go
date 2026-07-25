package serror

import (
	"errors"
	"testing"
)

func TestWrapReturnsNilForNilError(t *testing.T) {
	if wrapped := Wrap(KindInvalid, "test", "", nil); wrapped != nil {
		t.Fatal("expected nil")
	}
}

func TestWrapProducesStructuredError(t *testing.T) {
	inner := errors.New("disk full")
	wrapped := Wrap(KindIO, "write", "/var/log", inner)
	if wrapped == nil {
		t.Fatal("expected non-nil")
	}
	var se *Error
	if !errors.As(wrapped, &se) {
		t.Fatal("expected *serror.Error")
	}
	if se.Kind != KindIO {
		t.Fatalf("expected IO, got %s", se.Kind)
	}
	if se.Operation != "write" {
		t.Fatalf("expected write, got %s", se.Operation)
	}
	if se.Path != "/var/log" {
		t.Fatalf("expected /var/log, got %s", se.Path)
	}
	if !errors.Is(wrapped, inner) {
		t.Fatal("Unwrap should return inner error")
	}
}

func TestWrapWithoutPath(t *testing.T) {
	inner := errors.New("bad format")
	wrapped := Wrap(KindInvalid, "parse", "", inner)
	var se *Error
	if !errors.As(wrapped, &se) {
		t.Fatal("expected *serror.Error")
	}
	if se.Path != "" {
		t.Fatalf("expected empty path, got %s", se.Path)
	}
}

func TestErrorAllKinds(t *testing.T) {
	kinds := []Kind{KindInvalid, KindIntegrity, KindUnsupported, KindUnsafe, KindIO, KindCancelled, KindRecoverable}
	for _, kind := range kinds {
		wrapped := Wrap(kind, "op", "/path", errors.New("err"))
		if wrapped == nil {
			t.Fatalf("wrap with kind %s returned nil", kind)
		}
		var se *Error
		if !errors.As(wrapped, &se) {
			t.Fatalf("expected *serror.Error for kind %s", kind)
		}
		if se.Kind != kind {
			t.Fatalf("kind mismatch: %s vs %s", se.Kind, kind)
		}
	}
}

func TestErrorMessageFormatWithPath(t *testing.T) {
	wrapped := Wrap(KindIntegrity, "verify", "/evidence/file.bin", errors.New("hash mismatch"))
	msg := wrapped.Error()
	if msg == "" {
		t.Fatal("error message must not be empty")
	}
}

func TestErrorMessageFormatWithoutPath(t *testing.T) {
	wrapped := Wrap(KindCancelled, "analyze", "", errors.New("interrupted"))
	msg := wrapped.Error()
	if msg == "" {
		t.Fatal("error message must not be empty")
	}
}

func TestErrorImplementsErrorInterface(t *testing.T) {
	var e error = &Error{Kind: KindUnsupported, Operation: "decode", Err: errors.New("unknown format")}
	if e.Error() == "" {
		t.Fatal("must implement error interface")
	}
}

func TestKindConstantsAreUnique(t *testing.T) {
	seen := map[Kind]bool{}
	for _, k := range []Kind{KindInvalid, KindIntegrity, KindUnsupported, KindUnsafe, KindIO, KindCancelled, KindRecoverable} {
		if seen[k] {
			t.Fatalf("duplicate kind %s", k)
		}
		seen[k] = true
	}
}
