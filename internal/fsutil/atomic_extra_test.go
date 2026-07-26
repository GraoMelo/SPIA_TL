package fsutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteAtomicClosureError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")

	err := WriteAtomic(path, 0o600, func(f *os.File) error {
		return os.ErrClosed
	})
	if err == nil {
		t.Fatal("expected error from closure")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".sepia-") && strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporary file not cleaned up: %s", e.Name())
		}
	}
}

func TestWriteJSONAtomicMarshalError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.json")

	err := WriteJSONAtomic(path, func() int { return 0 }, 0o600)
	if err == nil {
		t.Fatal("expected marshal error")
	}
}
