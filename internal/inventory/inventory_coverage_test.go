package inventory

import (
	"context"
	"crypto/sha256"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func resetFileOps(t *testing.T) {
	t.Helper()
	lstatFile, relPath, openFile, readPrefix, copyFile, closeFile, newHash = os.Lstat, filepath.Rel, os.Open, io.ReadFull, io.Copy, func(file *os.File) error { return file.Close() }, func() hash.Hash { return sha256.New() }
	t.Cleanup(func() {
		lstatFile, relPath, openFile, readPrefix, copyFile, closeFile, newHash = os.Lstat, filepath.Rel, os.Open, io.ReadFull, io.Copy, func(file *os.File) error { return file.Close() }, func() hash.Hash { return sha256.New() }
	})
}

func TestWalkErrorsAndPrefetchRoute(t *testing.T) {
	if err := Walk(context.Background(), filepath.Join(t.TempDir(), "missing"), Options{}, func(domain.ArtifactRecord) error { return nil }); err == nil {
		t.Fatal("expected walk error")
	}
	boom := errors.New("boom")
	dir := t.TempDir()
	path := filepath.Join(dir, "entry.txt")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Walk(context.Background(), dir, Options{}, func(domain.ArtifactRecord) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("Walk emit error = %v", err)
	}
	if got := Route("entry", []byte{0, 0, 0, 0, 'S', 'C', 'C', 'A'}); len(got) != 1 || got[0] != "windows-prefetch" {
		t.Fatalf("Route = %v", got)
	}
	if got := Route("entry.pf", nil); len(got) != 1 || got[0] != "windows-prefetch" {
		t.Fatalf("Route = %v", got)
	}
}

func TestWalkFileOperationErrors(t *testing.T) {
	boom := errors.New("boom")
	path := filepath.Join(t.TempDir(), "entry")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		set  func()
	}{
		{"lstat", func() { lstatFile = func(string) (os.FileInfo, error) { return nil, boom } }},
		{"rel", func() { relPath = func(string, string) (string, error) { return "", boom } }},
		{"open", func() { openFile = func(string) (*os.File, error) { return nil, boom } }},
		{"read", func() { readPrefix = func(io.Reader, []byte) (int, error) { return 0, boom } }},
		{"copy", func() { copyFile = func(io.Writer, io.Reader) (int64, error) { return 0, boom } }},
		{"close", func() { closeFile = func(file *os.File) error { _ = file.Close(); return boom } }},
		{"hash", func() { newHash = func() hash.Hash { return failingHash{boom} } }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resetFileOps(t)
			test.set()
			if err := Walk(context.Background(), filepath.Dir(path), Options{}, func(domain.ArtifactRecord) error { return nil }); !errors.Is(err, boom) {
				t.Fatalf("Walk error = %v", err)
			}
		})
	}
}

func TestWalkStopsBetweenArtifactsWhenCancelled(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := Walk(ctx, dir, Options{}, func(domain.ArtifactRecord) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("Walk error = %v", err)
	}
}

type failingHash struct{ err error }

func (h failingHash) Write([]byte) (int, error) { return 0, h.err }
func (failingHash) Sum([]byte) []byte           { return nil }
func (failingHash) Reset()                      {}
func (failingHash) Size() int                   { return 0 }
func (failingHash) BlockSize() int              { return 0 }
