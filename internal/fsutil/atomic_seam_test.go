package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAtomicFilesystemErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	originalMkdirAll, originalCreateTemp, originalStat := mkdirAll, createTemp, stat
	originalRename, originalRemove := rename, remove
	originalChmod, originalSync, originalClose := chmod, syncFile, closeFile
	reset := func() {
		mkdirAll, createTemp, stat = originalMkdirAll, originalCreateTemp, originalStat
		rename, remove = originalRename, originalRemove
		chmod, syncFile, closeFile = originalChmod, originalSync, originalClose
	}
	t.Cleanup(reset)
	boom := errors.New("boom")
	for _, test := range []struct {
		name string
		set  func()
	}{
		{"mkdir", func() { mkdirAll = func(string, os.FileMode) error { return boom } }},
		{"temp", func() { createTemp = func(string, string) (*os.File, error) { return nil, boom } }},
		{"chmod", func() { chmod = func(*os.File, os.FileMode) error { return boom } }},
		{"sync", func() { syncFile = func(*os.File) error { return boom } }},
		{"close", func() { closeFile = func(f *os.File) error { _ = f.Close(); return boom } }},
		{"stat", func() { stat = func(string) (os.FileInfo, error) { return nil, boom } }},
		{"rename", func() { rename = func(string, string) error { return boom } }},
	} {
		t.Run(test.name, func(t *testing.T) {
			reset()
			test.set()
			if err := WriteAtomic(path, 0o600, func(*os.File) error { return nil }); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	t.Run("default adapters", func(t *testing.T) {
		reset()
		if err := WriteAtomic(path, 0o600, func(*os.File) error { return nil }); err != nil {
			t.Fatal(err)
		}
	})
}
