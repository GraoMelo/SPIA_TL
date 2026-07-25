package receipt

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/fsutil"
	"github.com/armorking/sepia/internal/workspace"
)

func TestReadStageRejectsMalformedReceiptAndAggregate(t *testing.T) {
	layout := testLayout(t)
	stage := "events"
	input := "input"
	path := filepath.Join(layout.State, "stages", stage+".json")
	writeFile(t, path, "{")
	if _, err := ReadStage(layout, stage, input); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("malformed marker error = %v", err)
	}

	marker := markerFor(stage, input, []domain.ReceiptRecord{{ReceiptID: "missing"}})
	writeJSON(t, path, marker)
	if _, err := ReadStage(layout, stage, input); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("missing receipt error = %v", err)
	}

	marker = markerFor(stage, input, nil)
	marker.OutputHash = "wrong"
	writeJSON(t, path, marker)
	if _, err := ReadStage(layout, stage, input); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("aggregate error = %v", err)
	}
}

func TestReadReceiptErrors(t *testing.T) {
	layout := testLayout(t)
	if _, err := ReadReceipt(layout, "missing"); !os.IsNotExist(err) {
		t.Fatalf("missing receipt error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(layout.Receipts, "bad.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReceipt(layout, "bad"); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("bad receipt error = %v", err)
	}
}

func TestRecoverReportsReceiptAndOutputProblems(t *testing.T) {
	layout := testLayout(t)
	writeFile(t, filepath.Join(layout.Receipts, "invalid.json"), "{")
	writeReceiptForCoverage(t, layout, domain.ReceiptRecord{ReceiptID: "unsafe", OutputPath: "../outside", OutputHash: "x"})
	writeReceiptForCoverage(t, layout, domain.ReceiptRecord{ReceiptID: "missing", OutputPath: "data/missing.jsonl", OutputHash: "x"})
	writeFile(t, filepath.Join(layout.Data, "orphan.jsonl"), "{}\n")
	report, err := Recover(layout, RecoveryOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range []string{"invalid_receipt", "unsafe_output_path", "missing_output", "orphan_output"} {
		if !hasIssueKind(report, issue) {
			t.Fatalf("missing %s in %+v", issue, report.Issues)
		}
	}
}

func TestValidJSONLAndHelpersErrors(t *testing.T) {
	layout := testLayout(t)
	if valid, _ := validJSONL(filepath.Join(layout.Data, "missing")); valid {
		t.Fatal("missing file is valid")
	}
	invalid := filepath.Join(layout.Data, "invalid.tmp")
	writeFile(t, invalid, "not json\n")
	if valid, detail := validJSONL(invalid); valid || !strings.Contains(detail, "line 1") {
		t.Fatalf("valid=%v detail=%q", valid, detail)
	}
	if _, err := readJSONLLines(filepath.Join(layout.Data, "missing")); err == nil {
		t.Fatal("missing JSONL did not fail")
	}
	if _, err := readJSONLLines(invalid); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("invalid JSONL error = %v", err)
	}
	if _, err := fileSHA256(filepath.Join(layout.Data, "missing")); err == nil {
		t.Fatal("missing hash did not fail")
	}
	for _, name := range []string{"x", "part-abc000.jsonl"} {
		if _, ok := fragmentIndex(name); ok {
			t.Fatalf("fragmentIndex(%q) accepted invalid name", name)
		}
	}
}

func TestNewWriterRejectsExistingProblems(t *testing.T) {
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 2
	opts := Options{JobID: "job", OperationID: "op", Stage: "events"}
	t.Run("invalid temporary", func(t *testing.T) {
		layout := testLayout(t)
		writeFile(t, filepath.Join(layout.Data, opts.Stage, "part-000000.tmp"), "")
		if _, err := NewWriter(layout, cfg, opts); !errors.Is(err, ErrDivergentOutput) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("receipt count mismatch", func(t *testing.T) {
		layout := testLayout(t)
		output := "data/events/part-000000-x.jsonl"
		full := filepath.Join(layout.Root, filepath.FromSlash(output))
		writeFile(t, full, "{}\n")
		hash, _ := fileSHA256(full)
		writeReceiptForCoverage(t, layout, domain.ReceiptRecord{SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: "one", OperationID: opts.OperationID, Stage: opts.Stage, Status: "committed", OutputPath: output, OutputHash: hash, RecordsWritten: 2})
		if _, err := NewWriter(layout, cfg, opts); !errors.Is(err, ErrDivergentOutput) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("invalid committed receipt", func(t *testing.T) {
		layout := testLayout(t)
		writeReceiptForCoverage(t, layout, domain.ReceiptRecord{SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: "one", OperationID: opts.OperationID, Stage: opts.Stage, Status: "committed", OutputPath: "data/events/part-000004-x.jsonl", OutputHash: "x", RecordsWritten: 0})
		if _, err := NewWriter(layout, cfg, opts); err == nil {
			t.Fatal("invalid committed receipt accepted")
		}
	})
}

func TestWriterEncodingAndExistingOutput(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 2
	opts := Options{JobID: "job", OperationID: "op", Stage: "events"}
	w, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(make(chan int)); err == nil {
		t.Fatal("unsupported prefix record encoded")
	}
	if err := w.Write(map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	// Re-flushing after the temporary file has been committed is a no-op.
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if len(w.Receipts()) != 1 {
		t.Fatal("receipt was not committed")
	}
}

func TestWriterCompletesFullTemporaryPrefix(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 2
	opts := Options{JobID: "job", OperationID: "op", Stage: "events"}
	writeFile(t, filepath.Join(layout.Data, opts.Stage, "part-000000.tmp"), "{\"n\":0}\n{\"n\":1}\n")
	w, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := w.Write(map[string]int{"n": i}); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.Receipts()) != 1 {
		t.Fatalf("receipts = %d", len(w.Receipts()))
	}
}

func TestCommittedFragmentsVariants(t *testing.T) {
	layout := testLayout(t)
	opts := Options{OperationID: "op", Stage: "events"}
	if err := os.Mkdir(filepath.Join(layout.Receipts, "directory.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(layout.Receipts, "broken.json"), "{")
	records, err := committedFragments(layout, opts)
	if err != nil || len(records) != 0 {
		t.Fatalf("records=%v err=%v", records, err)
	}
	output := "data/events/part-000001-x.jsonl"
	full := filepath.Join(layout.Root, filepath.FromSlash(output))
	writeFile(t, full, "{}\n")
	hash, _ := fileSHA256(full)
	writeReceiptForCoverage(t, layout, domain.ReceiptRecord{SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: "one", OperationID: "op", Stage: "events", Status: "committed", OutputPath: output, OutputHash: hash})
	if _, err := committedFragments(layout, opts); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("non-contiguous error = %v", err)
	}
	if err := os.WriteFile(full, []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := committedFragments(layout, opts); err == nil {
		t.Fatal("hash mismatch accepted")
	}
}

func TestFilesystemFailureSeams(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 1
	opts := Options{JobID: "job", OperationID: "op", Stage: "events"}
	originalMkdirAll, originalReadDir, originalStat := mkdirAll, readDir, stat
	originalGlob, originalRename, originalWriteJSON := glob, rename, writeJSONAtomic
	originalOpenFile := openFile
	t.Cleanup(func() {
		mkdirAll, readDir, stat = originalMkdirAll, originalReadDir, originalStat
		glob, rename, writeJSONAtomic, openFile = originalGlob, originalRename, originalWriteJSON, originalOpenFile
	})
	mkdirAll = func(string, os.FileMode) error { return errors.New("mkdir") }
	if _, err := NewWriter(layout, cfg, opts); err == nil {
		t.Fatal("mkdir failure accepted")
	}
	mkdirAll = originalMkdirAll
	readDir = func(string) ([]os.DirEntry, error) { return nil, errors.New("read") }
	if _, err := NewWriter(layout, cfg, opts); err == nil {
		t.Fatal("read dir failure accepted")
	}
	readDir = originalReadDir
	stat = func(string) (os.FileInfo, error) { return nil, errors.New("stat") }
	if _, err := NewWriter(layout, cfg, opts); err == nil {
		t.Fatal("stat failure accepted")
	}
	stat = originalStat

	for _, failure := range []struct {
		name string
		set  func()
	}{
		{"open", func() { openFile = func(string, int, os.FileMode) (*os.File, error) { return nil, errors.New("open") } }},
		{"glob", func() { glob = func(string) ([]string, error) { return nil, errors.New("glob") } }},
		{"rename", func() { rename = func(string, string) error { return errors.New("rename") } }},
		{"receipt", func() { writeJSONAtomic = func(string, any, os.FileMode) error { return errors.New("receipt") } }},
	} {
		t.Run(failure.name, func(t *testing.T) {
			glob, rename, writeJSONAtomic, openFile = originalGlob, originalRename, originalWriteJSON, originalOpenFile
			failure.set()
			w, err := NewWriter(layout, cfg, Options{JobID: "job", OperationID: failure.name, Stage: failure.name})
			if err != nil {
				t.Fatal(err)
			}
			err = w.Write(map[string]int{"n": 1})
			if err == nil {
				t.Fatal("failure was not returned")
			}
		})
	}
}

func TestFlushFileFailures(t *testing.T) {
	for _, file := range []fragmentFile{&testFragment{writeErr: errors.New("write")}, &testFragment{syncErr: errors.New("sync")}, &testFragment{closeErr: errors.New("close")}} {
		w := &Writer{file: file, buffer: bufio.NewWriter(file), count: 1}
		if _, err := w.buffer.WriteString("x"); err != nil {
			// bufio delays write failures until Flush.
			if file.(*testFragment).writeErr == nil {
				t.Fatal(err)
			}
		}
		if _, ok := file.(*testFragment); !ok {
			t.Fatal("unexpected test file")
		}
		if err := w.Flush(); err == nil {
			t.Fatal("file failure was not returned")
		}
	}
}

type testFragment struct {
	writeErr error
	syncErr  error
	closeErr error
}

func (f *testFragment) Write(data []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return len(data), nil
}
func (f *testFragment) Sync() error  { return f.syncErr }
func (f *testFragment) Close() error { return f.closeErr }

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data))
}

func writeReceiptForCoverage(t *testing.T, layout workspace.Layout, record domain.ReceiptRecord) {
	t.Helper()
	if err := fsutil.WriteJSONAtomic(filepath.Join(layout.Receipts, record.ReceiptID+".json"), record, 0o600); err != nil {
		t.Fatal(err)
	}
}

func hasIssueKind(report RecoveryReport, kind string) bool {
	for _, issue := range report.Issues {
		if issue.Kind == kind {
			return true
		}
	}
	return false
}

func TestResidualIOFailures(t *testing.T) {
	boom := errors.New("boom")
	originalMkdir, originalStat, originalGlob, originalRename := mkdirAll, stat, glob, rename
	originalRemove, originalReadDir, originalOpenFile := remove, readDir, openFile
	originalOpen, originalCopy, originalRel, originalWalk := open, copyFile, rel, walkDir
	originalWrite := writeJSONAtomic
	t.Cleanup(func() {
		mkdirAll, stat, glob, rename = originalMkdir, originalStat, originalGlob, originalRename
		remove, readDir, openFile = originalRemove, originalReadDir, originalOpenFile
		open, copyFile, rel, walkDir, writeJSONAtomic = originalOpen, originalCopy, originalRel, originalWalk, originalWrite
	})
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 2
	opts := Options{JobID: "job", OperationID: "op", Stage: "events"}

	t.Run("second fragment directory", func(t *testing.T) {
		calls := 0
		mkdirAll = func(path string, mode os.FileMode) error {
			calls++
			if calls == 2 {
				return boom
			}
			return originalMkdir(path, mode)
		}
		if _, err := NewWriter(testLayout(t), cfg, opts); err == nil {
			t.Fatal("expected error")
		}
		mkdirAll = originalMkdir
	})
	t.Run("invalid committed JSONL", func(t *testing.T) {
		layout := testLayout(t)
		output := "data/events/part-000000-x.jsonl"
		full := filepath.Join(layout.Root, filepath.FromSlash(output))
		writeFile(t, full, "not-json\n")
		hash, _ := fileSHA256(full)
		writeReceiptForCoverage(t, layout, domain.ReceiptRecord{SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: "one", OperationID: opts.OperationID, Stage: opts.Stage, Status: "committed", OutputPath: output, OutputHash: hash})
		if _, err := NewWriter(layout, cfg, opts); !errors.Is(err, ErrDivergentOutput) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("encoder after prefix encoding", func(t *testing.T) {
		value := &alternatingJSON{}
		file := &testFragment{}
		w := &Writer{file: file, buffer: bufio.NewWriter(file), encoder: json.NewEncoder(bufio.NewWriter(file))}
		if err := w.Write(value); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("existing immutable output", func(t *testing.T) {
		for _, contents := range []string{"{\"n\":1}\n", "different"} {
			layout := testLayout(t)
			w, err := NewWriter(layout, cfg, opts)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.Write(map[string]int{"n": 1}); err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256([]byte("{\"n\":1}\n"))
			output := filepath.Join(layout.Data, opts.Stage, "part-000000-"+hex.EncodeToString(digest[:])+".jsonl")
			writeFile(t, output, contents)
			err = w.Flush()
			if contents == "different" && err == nil {
				t.Fatal("expected immutable mismatch")
			}
			if contents != "different" && err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("flush seams", func(t *testing.T) {
		for _, set := range []func(){
			func() { glob = func(string) ([]string, error) { return []string{"other"}, nil } },
			func() { rel = func(string, string) (string, error) { return "", boom } },
			func() {
				stat = func(path string) (os.FileInfo, error) {
					if strings.Contains(path, "receipts") {
						return nil, boom
					}
					return originalStat(path)
				}
			},
		} {
			glob, rel, stat = originalGlob, originalRel, originalStat
			set()
			w, err := NewWriter(testLayout(t), cfg, opts)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.Write(map[string]int{"n": 1}); err != nil {
				t.Fatal(err)
			}
			if err := w.Flush(); err == nil {
				t.Fatal("expected error")
			}
		}
		glob, rel, stat = originalGlob, originalRel, originalStat
	})
	t.Run("flush output stat", func(t *testing.T) {
		w, err := NewWriter(testLayout(t), cfg, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Write(map[string]int{"n": 1}); err != nil {
			t.Fatal(err)
		}
		stat = func(string) (os.FileInfo, error) { return nil, boom }
		if err := w.Flush(); err == nil {
			t.Fatal("expected error")
		}
		stat = originalStat
	})
	t.Run("resume close and failures", func(t *testing.T) {
		for _, set := range []func(){
			nil,
			func() { open = func(string) (*os.File, error) { return nil, boom } },
			func() { copyFile = func(io.Writer, io.Reader) (int64, error) { return 0, boom } },
			func() { openFile = func(string, int, os.FileMode) (*os.File, error) { return nil, boom } },
		} {
			open, copyFile, openFile = originalOpen, originalCopy, originalOpenFile
			layout := testLayout(t)
			writeFile(t, filepath.Join(layout.Data, opts.Stage, "part-000000.tmp"), "{\"n\":1}\n")
			w, err := NewWriter(layout, cfg, opts)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.Write(map[string]int{"n": 1}); err != nil {
				t.Fatal(err)
			}
			if set != nil {
				set()
			}
			err = w.Close()
			if set == nil && err != nil {
				t.Fatal(err)
			}
			if set != nil && err == nil {
				t.Fatal("expected error")
			}
		}
		open, copyFile, openFile = originalOpen, originalCopy, originalOpenFile
	})
	t.Run("full temporary resume open failure", func(t *testing.T) {
		layout := testLayout(t)
		writeFile(t, filepath.Join(layout.Data, opts.Stage, "part-000000.tmp"), "{\"n\":1}\n{\"n\":2}\n")
		w, err := NewWriter(layout, cfg, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Write(map[string]int{"n": 1}); err != nil {
			t.Fatal(err)
		}
		openFile = func(string, int, os.FileMode) (*os.File, error) { return nil, boom }
		if err := w.Write(map[string]int{"n": 2}); err == nil {
			t.Fatal("expected error")
		}
		openFile = originalOpenFile
	})
	t.Run("committed fragment IO", func(t *testing.T) {
		readDir = func(string) ([]os.DirEntry, error) { return nil, os.ErrNotExist }
		if records, err := committedFragments(testLayout(t), opts); err != nil || records != nil {
			t.Fatalf("records=%v err=%v", records, err)
		}
		readDir = originalReadDir
		layout := testLayout(t)
		writeFile(t, filepath.Join(layout.Receipts, "one.json"), "{}")
		open = func(string) (*os.File, error) { return nil, boom }
		if _, err := committedFragments(layout, opts); err == nil {
			t.Fatal("expected error")
		}
		open = originalOpen
	})
	t.Run("scanner and hash copy", func(t *testing.T) {
		path := filepath.Join(testLayout(t).Data, "large.tmp")
		writeFile(t, path, strings.Repeat("x", 16*1024*1024+1))
		if valid, _ := validJSONL(path); valid {
			t.Fatal("expected scanner failure")
		}
		if _, err := readJSONLLines(path); err == nil {
			t.Fatal("expected scanner failure")
		}
		copyFile = func(io.Writer, io.Reader) (int64, error) { return 0, boom }
		if _, err := fileSHA256(path); err == nil {
			t.Fatal("expected error")
		}
		copyFile = originalCopy
	})
}

func TestMarkerAndRecoveryIOFailures(t *testing.T) {
	boom := errors.New("boom")
	originalOpen, originalRemove, originalWalk, originalWrite := open, remove, walkDir, writeJSONAtomic
	t.Cleanup(func() {
		open, remove, walkDir, writeJSONAtomic = originalOpen, originalRemove, originalWalk, originalWrite
	})
	layout := testLayout(t)
	if _, err := CommitStage(layout, "stage", "input", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitStage(layout, "stage", "input", []domain.ReceiptRecord{{ReceiptID: "changed"}}, nil); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("error = %v", err)
	}
	writeJSONAtomic = func(string, any, os.FileMode) error { return boom }
	if _, err := CommitStage(layout, "new", "input", nil, nil); err == nil {
		t.Fatal("expected error")
	}
	writeJSONAtomic = originalWrite

	writeFile(t, filepath.Join(layout.Receipts, "one.json"), "{}")
	open = func(string) (*os.File, error) { return nil, boom }
	if _, err := Recover(layout, RecoveryOptions{}); err == nil {
		t.Fatal("expected receipt error")
	}
	open = originalOpen
	walkDir = func(root string, fn fs.WalkDirFunc) error {
		if root == layout.Receipts {
			return boom
		}
		return nil
	}
	if _, err := Recover(layout, RecoveryOptions{}); err == nil {
		t.Fatal("expected receipt walk error")
	}
	walkDir = func(root string, fn fs.WalkDirFunc) error {
		if root == layout.Receipts {
			return nil
		}
		return boom
	}
	if _, err := Recover(layout, RecoveryOptions{}); err == nil {
		t.Fatal("expected output walk error")
	}
	walkDir = originalWalk

	if err := os.Remove(filepath.Join(layout.Receipts, "one.json")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(layout.Data, "output.jsonl"), "{}\n")
	open = func(string) (*os.File, error) { return nil, boom }
	if _, err := Recover(layout, RecoveryOptions{}); err == nil {
		t.Fatal("expected hash error")
	}
	open = originalOpen
	writeFile(t, filepath.Join(layout.Data, "bad.tmp"), "bad")
	remove = func(string) error { return boom }
	if _, err := Recover(layout, RecoveryOptions{}); err == nil {
		t.Fatal("expected remove error")
	}
}

type alternatingJSON struct{ encoded bool }

func (v *alternatingJSON) MarshalJSON() ([]byte, error) {
	if v.encoded {
		return nil, errors.New("encode")
	}
	v.encoded = true
	return []byte("{}"), nil
}
