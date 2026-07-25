package search

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

type failingIndexWriter struct{ err error }

func (w failingIndexWriter) Write([]byte) (int, error) { return 0, w.err }
func (w failingIndexWriter) Flush() error              { return w.err }

type flushFailingIndexWriter struct{ err error }

func (flushFailingIndexWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w flushFailingIndexWriter) Flush() error              { return w.err }

func TestIndexErrorSeams(t *testing.T) {
	boom := errors.New("boom")
	originalMarshal, originalWriter, originalClose, originalAdd := marshalIndexEvent, newIndexWriter, closeIndexFile, addToIndex
	t.Cleanup(func() {
		marshalIndexEvent, newIndexWriter, closeIndexFile, addToIndex = originalMarshal, originalWriter, originalClose, originalAdd
	})
	x := New()
	if err := x.Add(context.Background(), domain.EventRecord{EventID: "one", Description: "event"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "index.jsonl")
	marshalIndexEvent = func(any) ([]byte, error) { return nil, boom }
	if err := x.Save(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("marshal error = %v", err)
	}
	marshalIndexEvent = originalMarshal
	newIndexWriter = func(io.Writer) indexWriter { return failingIndexWriter{boom} }
	if err := x.Save(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("write error = %v", err)
	}
	newIndexWriter = func(io.Writer) indexWriter { return flushFailingIndexWriter{boom} }
	if err := x.Save(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("flush error = %v", err)
	}
	newIndexWriter = originalWriter
	closeIndexFile = func(f *os.File) error {
		_ = f.Close()
		return boom
	}
	if err := New().Save(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("close error = %v", err)
	}
	closeIndexFile = originalClose
	if err := os.WriteFile(path, []byte(`{"event_id":"one"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	addToIndex = func(*Index, context.Context, domain.EventRecord) error { return boom }
	if _, err := Load(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("load add error = %v", err)
	}
}
