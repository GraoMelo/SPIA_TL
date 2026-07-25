package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLockHeldError_Error(t *testing.T) {
	now := time.Now().UTC()
	err := &LockHeldError{
		Info:  LockInfo{PID: 42, AcquiredUTC: now},
		Stale: true,
	}
	msg := err.Error()
	if !strings.Contains(msg, "stale") {
		t.Fatal("stale error should contain 'stale'")
	}
	if !strings.Contains(msg, now.Format(time.RFC3339)) {
		t.Fatal("stale error should contain RFC3339 timestamp")
	}

	err2 := &LockHeldError{
		Info: LockInfo{PID: 99, AcquiredUTC: now},
	}
	msg2 := err2.Error()
	if !strings.Contains(msg2, "locked by pid 99") {
		t.Fatal("non-stale error should mention pid")
	}
}

func TestRelease_TokenMismatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	lock, err := AcquireLock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	wrong := &Lock{path: path, token: "different-token"}
	err = wrong.Release()
	if err == nil {
		t.Fatal("expected error for token mismatch")
	}
	if !strings.Contains(err.Error(), "refusing to remove a lock owned by another process") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOpen_CorruptedMetadata(t *testing.T) {
	dir := t.TempDir()
	layout := Paths(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.Metadata, []byte("{invalid json}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Open(dir)
	if err == nil {
		t.Fatal("expected error for corrupted metadata")
	}
	if !strings.Contains(err.Error(), "decode") {
		t.Fatalf("expected decode error, got: %v", err)
	}
}

func TestOpen_InvalidSchema(t *testing.T) {
	dir := t.TempDir()
	layout := Paths(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta := Metadata{
		SchemaVersion: "invalid-schema-v1",
		OperationID:   "op-1",
		JobID:         "job-1",
	}
	data, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.Metadata, data, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = Open(dir)
	if err == nil {
		t.Fatal("expected error for invalid schema")
	}
}

func TestCreate_ChildWorkspace(t *testing.T) {
	root := t.TempDir()
	_, err := Create(root, Metadata{OperationID: "parent", JobID: "job-1"})
	if err != nil {
		t.Fatal(err)
	}
	childRoot := filepath.Join(root, "child")
	child, err := Create(childRoot, Metadata{OperationID: "child", JobID: "job-2"})
	if err != nil {
		t.Fatal(err)
	}
	if child.Root != childRoot {
		t.Fatalf("expected root %s, got %s", childRoot, child.Root)
	}
}

func TestAcquireLock_CorruptedLock(t *testing.T) {
	dir := t.TempDir()
	layout := Paths(dir)
	if err := os.MkdirAll(filepath.Dir(layout.Lock), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.Lock, []byte("{invalid json}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := AcquireLock(layout.Lock, time.Hour)
	if err == nil {
		t.Fatal("expected error for corrupted lock")
	}
	if !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReadLock_CorruptedJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	if err := os.WriteFile(path, []byte("{not json}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := readLock(path)
	if err == nil {
		t.Fatal("expected decode error")
	}
	if !strings.Contains(err.Error(), "decode") {
		t.Fatalf("expected decode error in message, got: %v", err)
	}
}

func TestWriteLock_HappyPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	info := LockInfo{
		Token:       "test-token",
		PID:         12345,
		AcquiredUTC: time.Now().UTC(),
	}
	if err := writeLock(f, info); err != nil {
		t.Fatalf("writeLock failed: %v", err)
	}
	readInfo, err := readLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if readInfo.Token != "test-token" || readInfo.PID != 12345 {
		t.Fatal("written info does not match")
	}
}
