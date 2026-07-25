package bundle

import (
	"bytes"
	"errors"
	"testing"
)

func TestCanonicalizationFailureSeams(t *testing.T) {
	originalWrite, originalEncode := canonicalWrite, encodeCanonicalString
	t.Cleanup(func() {
		canonicalWrite = originalWrite
		encodeCanonicalString = originalEncode
	})
	fail := errors.New("write failure")
	canonicalWrite = func(*bytes.Buffer, any) error { return fail }
	if _, err := Canonicalize([]byte(`null`)); !errors.Is(err, fail) {
		t.Fatalf("Canonicalize error = %v", err)
	}
	canonicalWrite = func(*bytes.Buffer, any) error { return fail }
	if err := writeCanonical(&bytes.Buffer{}, []any{"item"}); !errors.Is(err, fail) {
		t.Fatalf("array error = %v", err)
	}
	canonicalWrite = func(out *bytes.Buffer, value any) error {
		if value == "key" {
			return fail
		}
		return originalWrite(out, value)
	}
	if err := writeCanonical(&bytes.Buffer{}, map[string]any{"key": "value"}); !errors.Is(err, fail) {
		t.Fatalf("map key error = %v", err)
	}
	canonicalWrite = func(out *bytes.Buffer, value any) error {
		if value == "value" {
			return fail
		}
		return originalWrite(out, value)
	}
	if err := writeCanonical(&bytes.Buffer{}, map[string]any{"key": "value"}); !errors.Is(err, fail) {
		t.Fatalf("map value error = %v", err)
	}
	canonicalWrite = originalWrite
	encodeCanonicalString = func(string) ([]byte, error) { return nil, fail }
	if err := writeCanonical(&bytes.Buffer{}, "value"); !errors.Is(err, fail) {
		t.Fatalf("string encoding error = %v", err)
	}
}

func TestCanonicalizeFalseAndTrailingSyntax(t *testing.T) {
	if got, err := Canonicalize([]byte(`false`)); err != nil || string(got) != "false" {
		t.Fatalf("false = %q, %v", got, err)
	}
	if _, err := Canonicalize([]byte(`{} trailing`)); err == nil {
		t.Fatal("expected trailing JSON syntax error")
	}
}
