package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAtomicRefusesOverwrite(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "receipt.json")
	if err := WriteJSONAtomic(path, map[string]int{"value": 1}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSONAtomic(path, map[string]int{"value": 2}, 0o600); err == nil {
		t.Fatal("expected immutable output error")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\n  \"value\": 1\n}\n" {
		t.Fatalf("unexpected content: %s", data)
	}
}
