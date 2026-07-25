package workspace

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestCreateStableIDAndStaleLock(t *testing.T) {
	root := t.TempDir() + string(os.PathSeparator) + "operation"
	layout, err := Create(root, Metadata{OperationID: "op-1", JobID: "job-1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{layout.Metadata, layout.Data, layout.Receipts, layout.State} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("layout path %q: %v", path, err)
		}
	}
	if StableID("a", "bc") == StableID("ab", "c") {
		t.Fatal("length-delimited stable IDs must not be ambiguous")
	}

	lock, err := AcquireLock(layout.Lock, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	time.Sleep(2 * time.Millisecond)
	_, err = AcquireLock(layout.Lock, time.Nanosecond)
	var held *LockHeldError
	if !errors.As(err, &held) || !held.Stale {
		t.Fatalf("expected stale lock error, got %v", err)
	}
	if _, err := os.Stat(layout.Lock); err != nil {
		t.Fatalf("stale lock was removed: %v", err)
	}
}
