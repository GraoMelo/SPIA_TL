package export

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestWriteAllEmptyDirectory(t *testing.T) {
	_, err := WriteAll(Config{}, Dataset{})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "export directory is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestHashFileNonExistent(t *testing.T) {
	_, err := hashFile(filepath.Join(t.TempDir(), "nonexistent"))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestWriteJSONLEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := writeJSONL(&buf, []domain.EventRecord{}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Fatal("expected empty output")
	}
}

func TestWriteCSV(t *testing.T) {
	var buf bytes.Buffer
	if err := writeCSV(&buf, []domain.EventRecord{
		{EventID: "E-001", Severity: "low", Description: "csv test"},
	}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty output")
	}
}

func TestWriteErrorJSONL(t *testing.T) {
	var buf bytes.Buffer
	if err := writeErrorJSONL(&buf, []string{"err1", "err2"}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty output")
	}
}

func TestWriteErrorJSONLEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := writeErrorJSONL(&buf, nil); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Fatal("expected empty output")
	}
}

func TestWriteSeveritySVG(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSeveritySVG(&buf, map[string]int{"low": 1, "medium": 2, "high": 3}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty output")
	}
}

func TestWriteSeveritySVGSingle(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSeveritySVG(&buf, map[string]int{"critical": 5}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty output")
	}
}

func TestWriteSeveritySVGEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSeveritySVG(&buf, map[string]int{}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty output")
	}
}

func TestWriteSeverityPNG(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSeverityPNG(&buf, map[string]int{"low": 1, "high": 2}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty output")
	}
}

func TestWriteHTML(t *testing.T) {
	var buf bytes.Buffer
	summary := Summary{
		Events:   1,
		Severity: map[string]int{"low": 1},
	}
	data := Dataset{
		Timeline: []domain.EventRecord{{EventID: "E-001", Severity: "low"}},
	}
	if err := writeHTML(&buf, summary, data); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty output")
	}
}

func TestWriteHTMLEmptySeverity(t *testing.T) {
	var buf bytes.Buffer
	summary := Summary{Severity: map[string]int{}}
	if err := writeHTML(&buf, summary, Dataset{}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty output")
	}
}

func TestWriteAllMultipleFormats(t *testing.T) {
	stamp := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	data := Dataset{
		Timeline: []domain.EventRecord{
			{EventID: "E-001", Severity: "low", HostID: "host1", TimestampUTC: &stamp, Description: "event one"},
			{EventID: "E-002", Severity: "high", HostID: "host2", TimestampUTC: &stamp, Description: "event two"},
		},
		Insights: []domain.InsightRecord{
			{Title: "Test Insight", Severity: "high", Confidence: 0.9, Reason: "reason"},
		},
		Episodes: []domain.EpisodeRecord{
			{Title: "Test Episode", FirstSeen: stamp, LastSeen: stamp, EventIDs: []string{"E-001"}},
		},
		Coverage: map[string]any{"total": 100.0},
		Errors:   []string{"test error message"},
	}
	dir := t.TempDir()
	result, err := WriteAll(Config{Directory: dir, JobID: "job", OperationID: "op", SepiaVersion: "test"}, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Artifacts) != 11 {
		t.Fatalf("got %d artifacts, want 11", len(result.Artifacts))
	}
	for _, artifact := range result.Artifacts {
		if _, err := os.Stat(artifact.Path); err != nil {
			t.Errorf("artifact missing: %s", artifact.Path)
			continue
		}
		got, err := hashFile(artifact.Path)
		if err != nil || got != artifact.SHA256 {
			t.Errorf("hash mismatch for %s: got %s, want %s, err=%v", artifact.Path, got, artifact.SHA256, err)
		}
	}
}

func TestWriteAllSingleEvent(t *testing.T) {
	stamp := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	data := Dataset{
		Timeline: []domain.EventRecord{
			{EventID: "E-001", Severity: "low", HostID: "h1", TimestampUTC: &stamp, Description: "single"},
		},
	}
	dir := t.TempDir()
	result, err := WriteAll(Config{Directory: dir, JobID: "job", SepiaVersion: "test"}, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Artifacts) != 11 {
		t.Fatalf("got %d artifacts, want 11", len(result.Artifacts))
	}
	for _, artifact := range result.Artifacts {
		if _, err := os.Stat(artifact.Path); err != nil {
			t.Errorf("artifact missing: %s", artifact.Path)
			continue
		}
		got, err := hashFile(artifact.Path)
		if err != nil || got != artifact.SHA256 {
			t.Errorf("hash mismatch for %s: got %s, want %s, err=%v", artifact.Path, got, artifact.SHA256, err)
		}
	}
}
