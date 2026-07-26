package export

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/fsutil"
)

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestWritersPropagateWriteErrors(t *testing.T) {
	boom := errors.New("boom")
	for _, write := range []func(failingWriter) error{
		func(w failingWriter) error { return writeJSONL(w, []domain.EventRecord{{}}) },
		func(w failingWriter) error { return writeCSV(w, []domain.EventRecord{{}}) },
		func(w failingWriter) error { return writeErrorJSONL(w, []string{"error"}) },
		func(w failingWriter) error { return writeSeveritySVG(w, map[string]int{"low": 1}) },
	} {
		if err := write(failingWriter{boom}); !errors.Is(err, boom) {
			t.Fatalf("writer error = %v", err)
		}
	}
}

func TestSummarizeUnspecifiedSeverity(t *testing.T) {
	summary := summarize(Dataset{Timeline: []domain.EventRecord{{}}})
	if summary.Severity["unspecified"] != 1 {
		t.Fatalf("summary = %#v", summary)
	}
}

func TestBufferedAndTemplateWritersPropagateErrors(t *testing.T) {
	boom := errors.New("boom")
	large := strings.Repeat("x", 8192)
	if err := writeCSV(failingWriter{boom}, []domain.EventRecord{{Description: large}, {Description: large}}); !errors.Is(err, boom) {
		t.Fatalf("CSV error = %v", err)
	}
	if err := writeHTML(failingWriter{boom}, Summary{Severity: map[string]int{}}, Dataset{}); !errors.Is(err, boom) {
		t.Fatalf("HTML error = %v", err)
	}
}

type failingCSVWriter struct{ err error }

func (w failingCSVWriter) Write([]string) error { return w.err }
func (failingCSVWriter) Flush()                 {}
func (w failingCSVWriter) Error() error         { return w.err }

type failAfterWriter struct {
	writes int
	err    error
}

func (w *failAfterWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes > 1 {
		return 0, w.err
	}
	return len(p), nil
}

func TestExportErrorSeams(t *testing.T) {
	boom := errors.New("boom")
	originalHash, originalReceipt, originalCopy, originalCSV := hashExportFile, writeExportReceipt, copyFileHash, newCSVWriter
	t.Cleanup(func() {
		hashExportFile, writeExportReceipt, copyFileHash, newCSVWriter = originalHash, originalReceipt, originalCopy, originalCSV
	})
	newCSVWriter = func(io.Writer) csvWriter { return failingCSVWriter{boom} }
	if err := writeCSV(io.Discard, nil); !errors.Is(err, boom) {
		t.Fatalf("CSV header error = %v", err)
	}
	newCSVWriter = originalCSV
	if err := writeSeveritySVG(&failAfterWriter{err: boom}, map[string]int{"low": 1}); !errors.Is(err, boom) {
		t.Fatalf("SVG bar error = %v", err)
	}
	if err := writeHTML(io.Discard, Summary{Severity: map[string]int{"high": 2}}, Dataset{}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte("input"), 0o600); err != nil {
		t.Fatal(err)
	}
	copyFileHash = func(io.Writer, io.Reader) (int64, error) { return 0, boom }
	if _, err := hashFile(path); !errors.Is(err, boom) {
		t.Fatalf("hash copy error = %v", err)
	}
	copyFileHash = originalCopy
	hashExportFile = func(string) (string, error) { return "", boom }
	if _, err := WriteAll(Config{Directory: t.TempDir()}, Dataset{}); !errors.Is(err, boom) {
		t.Fatalf("artifact hash error = %v", err)
	}
	hashExportFile = originalHash
	writeExportReceipt = func(string, any, os.FileMode) error { return boom }
	if _, err := WriteAll(Config{Directory: t.TempDir()}, Dataset{}); !errors.Is(err, boom) {
		t.Fatalf("receipt write error = %v", err)
	}
	writeExportReceipt = fsutil.WriteJSONAtomic
	hashExportFile = func(path string) (string, error) {
		if filepath.Base(path) == "export_receipt.json" {
			return "", boom
		}
		return hashFile(path)
	}
	if _, err := WriteAll(Config{Directory: t.TempDir()}, Dataset{}); !errors.Is(err, boom) {
		t.Fatalf("receipt hash error = %v", err)
	}
}
