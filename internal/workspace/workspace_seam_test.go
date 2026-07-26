package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFilesystemSeams(t *testing.T) {
	boom := errors.New("boom")
	originalWriteJSON := workspaceWriteJSONAtomic
	reset := func() {
		workspaceStat, workspaceMkdirAll, workspaceOpen, workspaceOpenFile, workspaceRemove, workspaceGetpid = os.Stat, os.MkdirAll, os.Open, os.OpenFile, os.Remove, os.Getpid
		workspaceWriteJSONAtomic = originalWriteJSON
		lockSync, lockClose = func(f *os.File) error { return f.Sync() }, func(f *os.File) error { return f.Close() }
		lockEncode = func(f *os.File, info LockInfo) error { return json.NewEncoder(f).Encode(info) }
	}
	t.Cleanup(reset)
	t.Run("create stat", func(t *testing.T) {
		workspaceStat = func(string) (os.FileInfo, error) { return nil, boom }
		if _, err := Create(t.TempDir(), Metadata{OperationID: "o", JobID: "j"}); err == nil {
			t.Fatal("expected error")
		}
		reset()
	})
	t.Run("create mkdir", func(t *testing.T) {
		workspaceMkdirAll = func(string, os.FileMode) error { return boom }
		if _, err := Create(filepath.Join(t.TempDir(), "x"), Metadata{OperationID: "o", JobID: "j"}); err == nil {
			t.Fatal("expected error")
		}
		reset()
	})
	t.Run("create existing open", func(t *testing.T) {
		workspaceStat = func(string) (os.FileInfo, error) { return nil, nil }
		workspaceOpen = func(string) (*os.File, error) { return nil, boom }
		if _, err := Create(t.TempDir(), Metadata{OperationID: "o", JobID: "j"}); err == nil {
			t.Fatal("expected error")
		}
		reset()
	})
	t.Run("create metadata write", func(t *testing.T) {
		workspaceWriteJSONAtomic = func(string, any, os.FileMode) error { return boom }
		if _, err := Create(filepath.Join(t.TempDir(), "x"), Metadata{OperationID: "o", JobID: "j"}); err == nil {
			t.Fatal("expected error")
		}
		reset()
	})
	t.Run("lock mkdir", func(t *testing.T) {
		workspaceMkdirAll = func(string, os.FileMode) error { return boom }
		if _, err := AcquireLock(filepath.Join(t.TempDir(), "lock"), 0); err == nil {
			t.Fatal("expected error")
		}
		reset()
	})
	t.Run("lock open", func(t *testing.T) {
		workspaceOpenFile = func(string, int, os.FileMode) (*os.File, error) { return nil, boom }
		if _, err := AcquireLock(filepath.Join(t.TempDir(), "lock"), 0); err == nil {
			t.Fatal("expected error")
		}
		reset()
	})
	t.Run("release remove", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "lock")
		lock, err := AcquireLock(path, 0)
		if err != nil {
			t.Fatal(err)
		}
		workspaceRemove = func(string) error { return boom }
		if err := lock.Release(); err == nil {
			t.Fatal("expected error")
		}
		reset()
		_ = lock.Release()
	})
	t.Run("lock write failures", func(t *testing.T) {
		for _, set := range []func(){
			func() { lockEncode = func(*os.File, LockInfo) error { return boom } },
			func() { lockSync = func(*os.File) error { return boom } },
			func() { lockClose = func(f *os.File) error { _ = f.Close(); return boom } },
		} {
			reset()
			set()
			if _, err := AcquireLock(filepath.Join(t.TempDir(), "lock"), 0); err == nil {
				t.Fatal("expected error")
			}
		}
		reset()
	})
	t.Run("read lock open", func(t *testing.T) {
		workspaceOpen = func(string) (*os.File, error) { return nil, boom }
		if _, err := readLock("ignored"); err == nil {
			t.Fatal("expected error")
		}
		reset()
	})
	t.Run("release missing and read failure", func(t *testing.T) {
		if err := (&Lock{path: filepath.Join(t.TempDir(), "missing")}).Release(); err != nil {
			t.Fatal(err)
		}
		workspaceOpen = func(string) (*os.File, error) { return nil, boom }
		if err := (&Lock{path: "ignored"}).Release(); err == nil {
			t.Fatal("expected error")
		}
		reset()
	})
}
