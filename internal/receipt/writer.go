package receipt

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/fsutil"
	"github.com/armorking/sepia/internal/version"
	"github.com/armorking/sepia/internal/workspace"
)

type Options struct {
	JobID       string
	OperationID string
	HostID      string
	Stage       string
}

type Writer struct {
	layout      workspace.Layout
	opts        Options
	limit       int
	index       int
	count       int64
	file        fragmentFile
	buffer      *bufio.Writer
	encoder     *json.Encoder
	hash        hash.Hash
	tmpPath     string
	receipts    []domain.ReceiptRecord
	prefix      [][]byte
	prefixAt    int
	resumeTmp   string
	resumeCount int64
}

type fragmentFile interface {
	io.Writer
	Sync() error
	Close() error
}

var (
	mkdirAll        = os.MkdirAll
	stat            = os.Stat
	glob            = filepath.Glob
	rename          = os.Rename
	remove          = os.Remove
	readDir         = os.ReadDir
	openFile        = os.OpenFile
	open            = os.Open
	copyFile        = io.Copy
	rel             = filepath.Rel
	writeJSONAtomic = fsutil.WriteJSONAtomic
	walkDir         = filepath.WalkDir
)

var ErrDivergentOutput = errors.New("existing output diverges from deterministic prefix")

// NewWriter resumes after the highest committed fragment for this operation and stage.
func NewWriter(layout workspace.Layout, cfg config.Config, opts Options) (*Writer, error) {
	if opts.JobID == "" || opts.OperationID == "" || opts.Stage == "" {
		return nil, errors.New("job_id, operation_id and stage are required")
	}
	if filepath.Base(opts.Stage) != opts.Stage || opts.Stage == "." || opts.Stage == ".." {
		return nil, errors.New("stage must be a single safe path component")
	}
	if cfg.JSONLFragmentRecords <= 0 {
		return nil, errors.New("JSONLFragmentRecords must be positive")
	}
	if err := mkdirAll(filepath.Join(layout.Data, opts.Stage), 0o700); err != nil {
		return nil, fmt.Errorf("create fragment directory: %w", err)
	}
	if err := mkdirAll(layout.Receipts, 0o700); err != nil {
		return nil, fmt.Errorf("create receipt directory: %w", err)
	}
	w := &Writer{layout: layout, opts: opts, limit: cfg.JSONLFragmentRecords}
	committed, err := committedFragments(layout, opts)
	if err != nil {
		return nil, err
	}
	w.receipts = committed
	for _, record := range committed {
		if n, ok := fragmentIndex(filepath.Base(record.OutputPath)); ok && n >= w.index {
			w.index = n + 1
		}
		lines, err := readJSONLLines(filepath.Join(layout.Root, filepath.FromSlash(record.OutputPath)))
		if err != nil {
			return nil, err
		}
		if int64(len(lines)) != record.RecordsWritten {
			return nil, fmt.Errorf("%w: receipt count mismatch for %s", ErrDivergentOutput, record.OutputPath)
		}
		w.prefix = append(w.prefix, lines...)
	}
	pending := filepath.Join(layout.Data, opts.Stage, fmt.Sprintf("part-%06d.tmp", w.index))
	if _, err := stat(pending); err == nil {
		lines, err := readJSONLLines(pending)
		if err != nil || len(lines) == 0 || len(lines) > w.limit {
			return nil, fmt.Errorf("%w: incomplete temporary fragment %s", ErrDivergentOutput, pending)
		}
		w.prefix = append(w.prefix, lines...)
		w.resumeTmp, w.resumeCount = pending, int64(len(lines))
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return w, nil
}

func (w *Writer) Write(record any) error {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(record); err != nil {
		return fmt.Errorf("encode JSONL record for prefix comparison: %w", err)
	}
	if w.prefixAt < len(w.prefix) {
		if !bytes.Equal(encoded.Bytes(), w.prefix[w.prefixAt]) {
			return fmt.Errorf("%w at record %d in stage %s", ErrDivergentOutput, w.prefixAt, w.opts.Stage)
		}
		w.prefixAt++
		if w.prefixAt == len(w.prefix) && w.resumeTmp != "" && w.resumeCount >= int64(w.limit) {
			if err := w.openFragment(); err != nil {
				return err
			}
			return w.Flush()
		}
		return nil
	}
	if w.file == nil {
		if err := w.openFragment(); err != nil {
			return err
		}
	}
	if err := w.encoder.Encode(record); err != nil {
		return fmt.Errorf("encode JSONL record: %w", err)
	}
	w.count++
	if w.count >= int64(w.limit) {
		return w.Flush()
	}
	return nil
}

func (w *Writer) Flush() error {
	if w.file == nil || w.count == 0 {
		return nil
	}
	if err := w.buffer.Flush(); err != nil {
		return fmt.Errorf("flush fragment: %w", err)
	}
	if err := w.file.Sync(); err != nil {
		return fmt.Errorf("sync fragment: %w", err)
	}
	if err := w.file.Close(); err != nil {
		return fmt.Errorf("close fragment: %w", err)
	}
	w.file = nil
	digest := hex.EncodeToString(w.hash.Sum(nil))
	name := fmt.Sprintf("part-%06d-%s.jsonl", w.index, digest)
	output := filepath.Join(w.layout.Data, w.opts.Stage, name)
	if matches, err := glob(filepath.Join(w.layout.Data, w.opts.Stage, fmt.Sprintf("part-%06d-*.jsonl", w.index))); err != nil {
		return fmt.Errorf("inspect immutable fragments: %w", err)
	} else if len(matches) > 0 && !containsPath(matches, output) {
		return fmt.Errorf("refusing to create a second immutable fragment at index %d", w.index)
	}
	if _, err := stat(output); errors.Is(err, os.ErrNotExist) {
		if err := rename(w.tmpPath, output); err != nil {
			return fmt.Errorf("commit fragment: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("inspect fragment output: %w", err)
	} else {
		existingHash, err := fileSHA256(output)
		if err != nil || existingHash != digest {
			return fmt.Errorf("refusing to overwrite immutable fragment %q", output)
		}
		_ = remove(w.tmpPath)
	}
	relOutput, err := rel(w.layout.Root, output)
	if err != nil {
		return fmt.Errorf("make output path relative: %w", err)
	}
	receiptID := workspace.StableID(w.opts.OperationID, w.opts.Stage, strconv.Itoa(w.index), digest)
	record := domain.ReceiptRecord{
		SchemaVersion: domain.ReceiptSchemaVersion,
		ReceiptID:     receiptID, JobID: w.opts.JobID, OperationID: w.opts.OperationID,
		HostID: w.opts.HostID, Stage: w.opts.Stage, Status: "committed",
		OutputPath: relOutput, OutputHash: digest, RecordsWritten: w.count,
		CompletedAtUTC: time.Now().UTC(), SepiaVersion: version.Version,
	}
	receiptPath := filepath.Join(w.layout.Receipts, receiptID+".json")
	if _, err := stat(receiptPath); errors.Is(err, os.ErrNotExist) {
		if err := writeJSONAtomic(receiptPath, record, 0o600); err != nil {
			return fmt.Errorf("commit receipt: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("inspect receipt: %w", err)
	}
	w.receipts = append(w.receipts, record)
	w.index++
	w.count = 0
	w.buffer, w.encoder, w.hash, w.tmpPath = nil, nil, nil, ""
	return nil
}

func (w *Writer) Close() error {
	if w.prefixAt != len(w.prefix) {
		return fmt.Errorf("%w: generated output ended at %d before existing record %d in stage %s", ErrDivergentOutput, w.prefixAt, len(w.prefix), w.opts.Stage)
	}
	if w.resumeTmp != "" && w.file == nil {
		if err := w.openFragment(); err != nil {
			return err
		}
	}
	return w.Flush()
}

func (w *Writer) Receipts() []domain.ReceiptRecord {
	result := make([]domain.ReceiptRecord, len(w.receipts))
	copy(result, w.receipts)
	return result
}

func (w *Writer) openFragment() error {
	w.tmpPath = filepath.Join(w.layout.Data, w.opts.Stage, fmt.Sprintf("part-%06d.tmp", w.index))
	if w.resumeTmp != "" {
		reader, err := open(w.resumeTmp)
		if err != nil {
			return fmt.Errorf("open temporary fragment for hash recovery: %w", err)
		}
		w.hash = sha256.New()
		if _, err := copyFile(w.hash, reader); err != nil {
			_ = reader.Close()
			return err
		}
		_ = reader.Close()
		f, err := openFile(w.resumeTmp, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return fmt.Errorf("resume temporary fragment: %w", err)
		}
		w.file, w.count = f, w.resumeCount
		w.buffer = bufio.NewWriter(io.MultiWriter(f, w.hash))
		w.encoder = json.NewEncoder(w.buffer)
		w.encoder.SetEscapeHTML(false)
		w.resumeTmp, w.resumeCount = "", 0
		return nil
	}
	f, err := openFile(w.tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create fragment temporary file: %w", err)
	}
	w.file = f
	w.hash = sha256.New()
	w.buffer = bufio.NewWriter(io.MultiWriter(f, w.hash))
	w.encoder = json.NewEncoder(w.buffer)
	w.encoder.SetEscapeHTML(false)
	return nil
}

func committedFragments(layout workspace.Layout, opts Options) ([]domain.ReceiptRecord, error) {
	entries, err := readDir(layout.Receipts)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read receipts: %w", err)
	}
	var records []domain.ReceiptRecord
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		f, err := open(filepath.Join(layout.Receipts, entry.Name()))
		if err != nil {
			return nil, err
		}
		var record domain.ReceiptRecord
		decodeErr := json.NewDecoder(f).Decode(&record)
		_ = f.Close()
		if decodeErr != nil {
			continue
		}
		if record.OperationID == opts.OperationID && record.Stage == opts.Stage && record.Status == "committed" {
			actual, err := fileSHA256(filepath.Join(layout.Root, filepath.FromSlash(record.OutputPath)))
			if err != nil || !strings.EqualFold(actual, record.OutputHash) {
				return nil, fmt.Errorf("committed fragment failed verification: %s", record.OutputPath)
			}
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].OutputPath < records[j].OutputPath })
	for i, record := range records {
		index, ok := fragmentIndex(filepath.Base(record.OutputPath))
		if !ok || index != i || record.SchemaVersion != domain.ReceiptSchemaVersion || record.RecordsWritten < 0 {
			return nil, fmt.Errorf("%w: invalid or non-contiguous receipt %s", ErrDivergentOutput, record.ReceiptID)
		}
	}
	return records, nil
}

func readJSONLLines(path string) ([][]byte, error) {
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var lines [][]byte
	for scanner.Scan() {
		if !json.Valid(scanner.Bytes()) {
			return nil, fmt.Errorf("%w: invalid JSONL in %s", ErrDivergentOutput, path)
		}
		line := append([]byte(nil), scanner.Bytes()...)
		line = append(line, '\n')
		lines = append(lines, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

func fragmentIndex(name string) (int, bool) {
	if !strings.HasPrefix(name, "part-") || len(name) < 11 {
		return 0, false
	}
	n, err := strconv.Atoi(name[5:11])
	return n, err == nil
}

func fileSHA256(path string) (string, error) {
	f, err := open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := copyFile(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func containsPath(paths []string, wanted string) bool {
	for _, path := range paths {
		if path == wanted {
			return true
		}
	}
	return false
}
