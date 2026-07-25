package yara

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestHashFileIOErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	reset := func() { yaraOpen, yaraCopy = os.Open, io.Copy }
	t.Cleanup(reset)
	boom := errors.New("boom")
	yaraOpen = func(string) (*os.File, error) { return nil, boom }
	if _, err := hashFile(path); err == nil {
		t.Fatal("expected open error")
	}
	reset()
	yaraCopy = func(io.Writer, io.Reader) (int64, error) { return 0, boom }
	if _, err := hashFile(path); err == nil {
		t.Fatal("expected copy error")
	}
}
