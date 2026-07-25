package export

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestWriteAllHashesReceiptsAndEscaping(t *testing.T) {
	stamp := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	data := Dataset{
		Timeline: []domain.EventRecord{{EventID: "=formula", HostID: "host", TimestampUTC: &stamp, Severity: "high", Description: "comma, quote \" and\nline", RawReference: domain.RawReference{ArtifactID: "RAW_SECRET"}}},
		Insights: []domain.InsightRecord{{Title: `<script>alert("x")</script>`, Reason: `<img src=x onerror=alert(1)>`, Severity: "high"}},
		Episodes: []domain.EpisodeRecord{{Title: `episode <unsafe>`, FirstSeen: stamp, LastSeen: stamp, EventIDs: []string{"=formula"}}},
	}
	dir := t.TempDir()
	result, err := WriteAll(Config{Directory: dir, JobID: "job", OperationID: "operation", SepiaVersion: "test"}, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Artifacts) != 11 {
		t.Fatalf("got %d artifacts", len(result.Artifacts))
	}
	for _, artifact := range result.Artifacts {
		actual, err := hashFile(artifact.Path)
		if err != nil || actual != artifact.SHA256 || artifact.Receipt.OutputHash != actual || artifact.Receipt.OutputPath != artifact.Path {
			t.Fatalf("invalid artifact receipt: %+v err=%v", artifact, err)
		}
	}

	htmlBytes, _ := os.ReadFile(filepath.Join(dir, "report.html"))
	html := string(htmlBytes)
	if strings.Contains(html, "<script>alert") || strings.Contains(html, "<img src=x") || strings.Contains(html, "RAW_SECRET") {
		t.Fatalf("unsafe or raw content leaked into HTML: %s", html)
	}
	if !strings.Contains(html, "&lt;script&gt;") || !strings.Contains(html, "<svg") {
		t.Fatal("HTML escaping or SVG chart missing")
	}

	csvFile, err := os.Open(filepath.Join(dir, "timeline.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(csvFile).ReadAll()
	_ = csvFile.Close()
	if err != nil || len(rows) != 2 || rows[1][10] != data.Timeline[0].Description {
		t.Fatalf("CSV did not round trip: rows=%q err=%v", rows, err)
	}

	var summary Summary
	content, _ := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err := json.Unmarshal(content, &summary); err != nil || summary.Events != 1 || summary.Severity["high"] != 1 {
		t.Fatalf("invalid summary: %+v err=%v", summary, err)
	}
	if _, err := WriteAll(Config{Directory: dir}, data); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("expected immutable output error, got %v", err)
	}
}
