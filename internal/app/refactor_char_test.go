package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/bundle"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/receipt"
	"github.com/armorking/sepia/internal/workspace"
)

// Characterization tests for runParseAndNormalize. These freeze selection,
// object materialization, warning formats/order, sorting and the marker-reuse
// path so a refactor can be proven behavior-preserving.

func charRunParseOptions(t *testing.T, syslogContent string) (AnalyzeOptions, workspace.Layout, workspace.Metadata, bundle.Result, string) {
	t.Helper()
	syslogPath := filepath.Join(t.TempDir(), "syslog")
	if err := os.WriteFile(syslogPath, []byte(syslogContent), 0o600); err != nil {
		t.Fatal(err)
	}
	validation := bundle.Result{
		Root: "root", SHA256: strings.Repeat("a", 64),
		ManifestInfo: bundle.ManifestSummary{ToolName: "octopus-hammer", BundleID: "HAMMER"},
		Inventory: []domain.ArtifactRecord{{
			ArtifactID: "ART-1", Status: "collected", OriginalPath: "/var/log/syslog", TargetPath: syslogPath,
			ParserCandidates: []string{"linux-syslog"}, SHA256: strings.Repeat("b", 64),
		}},
	}
	layout := appLayout(t)
	return AnalyzeOptions{}, layout, workspace.Metadata{OperationID: "op", JobID: "job"}, validation, syslogPath
}

func TestCharRunParseAndNormalizeHammerFlow(t *testing.T) {
	options, layout, metadata, validation, syslogPath := charRunParseOptions(t, "2024-07-24T12:00:00Z host sshd[10]: accepted login for alice\n2024-07-24T12:01:00Z host sudo[11]: alice ran id\n")
	check := func(string, int) error { return nil }
	advance := func(domain.JobState, string) error { return nil }
	events, selected, objects, marker, err := runParseAndNormalize(context.Background(), options, layout, config.Default(), metadata, "host", "OP", validation, "invhash", &AnalyzeResult{}, check, advance)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %d", len(events))
	}
	if len(selected) != 1 || selected[0].ArtifactID != "ART-1" {
		t.Fatalf("selected = %+v", selected)
	}
	if objects["ART-1"] != syslogPath {
		t.Fatalf("objects = %+v", objects)
	}
	if marker.Stage != "events" || marker.RecordsWritten != 2 {
		t.Fatalf("marker = %+v", marker)
	}
	if events[0].EventID == events[1].EventID {
		t.Fatal("event IDs must be unique")
	}
	if events[0].TimestampUTC == nil || events[1].TimestampUTC == nil {
		t.Fatal("events must have UTC timestamps")
	}
	if events[0].TimestampUTC.After(*events[1].TimestampUTC) {
		t.Fatalf("events not sorted: %v > %v", *events[0].TimestampUTC, *events[1].TimestampUTC)
	}
}

func TestCharRunParseAndNormalizeReuseAppendsWarnings(t *testing.T) {
	options, layout, metadata, validation, _ := charRunParseOptions(t, "Jul 24 12:00:00 host sshd[10]: accepted login for alice\n")
	check := func(string, int) error { return nil }
	advance := func(domain.JobState, string) error { return nil }
	first, _, _, firstMarker, err := runParseAndNormalize(context.Background(), options, layout, config.Default(), metadata, "host", "OP", validation, "invhash", &AnalyzeResult{}, check, advance)
	if err != nil {
		t.Fatal(err)
	}
	result := &AnalyzeResult{Warnings: []string{"existing"}}
	reused, selected, objects, marker, err := runParseAndNormalize(context.Background(), options, layout, config.Default(), metadata, "host", "OP", validation, "invhash", result, check, advance)
	if err != nil {
		t.Fatal(err)
	}
	if len(reused) != len(first) {
		t.Fatalf("reused events = %d, want %d", len(reused), len(first))
	}
	if len(selected) != 1 {
		t.Fatalf("selected = %+v", selected)
	}
	if len(objects) != 0 {
		t.Fatalf("objects should not be rebuilt on reuse, got %+v", objects)
	}
	if marker.OutputHash != firstMarker.OutputHash {
		t.Fatalf("marker output hash = %s, want %s", marker.OutputHash, firstMarker.OutputHash)
	}
	if len(result.Warnings) != 1 || result.Warnings[0] != "existing" {
		t.Fatalf("warnings = %+v", result.Warnings)
	}
}

func TestCharRunParseAndNormalizeMarkerOtherError(t *testing.T) {
	options, layout, metadata, validation, _ := charRunParseOptions(t, "Jul 24 12:00:00 host event\n")
	old := readStage
	readStage = func(l workspace.Layout, stage, input string) (receipt.StageMarker, error) {
		if stage == "events" {
			return receipt.StageMarker{}, errors.New("boom")
		}
		return old(l, stage, input)
	}
	t.Cleanup(func() { readStage = old })
	_, _, objects, _, err := runParseAndNormalize(context.Background(), options, layout, config.Default(), metadata, "host", "OP", validation, "invhash", &AnalyzeResult{}, func(string, int) error { return nil }, func(domain.JobState, string) error { return nil })
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
	if len(objects) != 1 {
		t.Fatalf("objects should be built before marker error, got %+v", objects)
	}
}

func TestCharRunParseAndNormalizeCheckFaultDuringParse(t *testing.T) {
	options, layout, metadata, validation, _ := charRunParseOptions(t, "Jul 24 12:00:00 host event\n")
	_, _, _, _, err := runParseAndNormalize(context.Background(), options, layout, config.Default(), metadata, "host", "OP", validation, "invhash", &AnalyzeResult{}, func(point string, i int) error {
		if point == "during_parse" {
			return errors.New("parse fault")
		}
		return nil
	}, func(domain.JobState, string) error { return nil })
	if err == nil || err.Error() != "parse fault" {
		t.Fatalf("err = %v", err)
	}
}

func TestCharRunParseAndNormalizeParserWarningsFormats(t *testing.T) {
	base := t.TempDir()
	bad := filepath.Join(base, "bad")
	if err := os.WriteFile(bad, []byte("notcolon"), 0o600); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(base, "partial")
	if err := os.WriteFile(partial, append([]byte("LPKSHHRH"), make([]byte, 10)...), 0o600); err != nil {
		t.Fatal(err)
	}
	validation := bundle.Result{
		Root: "root", SHA256: strings.Repeat("a", 64),
		ManifestInfo: bundle.ManifestSummary{ToolName: "octopus-hammer", BundleID: "HAMMER"},
		Inventory: []domain.ArtifactRecord{
			{ArtifactID: "ART-BAD", Status: "collected", OriginalPath: "/var/log/passwd", TargetPath: bad, ParserCandidates: []string{"linux-passwd"}, SHA256: strings.Repeat("c", 64)},
			{ArtifactID: "ART-PART", Status: "collected", OriginalPath: "/var/log/journal", TargetPath: partial, ParserCandidates: []string{"linux-journald"}, SHA256: strings.Repeat("d", 64)},
		},
	}
	layout := appLayout(t)
	result := &AnalyzeResult{}
	events, _, _, _, err := runParseAndNormalize(context.Background(), AnalyzeOptions{}, layout, config.Default(), workspace.Metadata{OperationID: "op", JobID: "job"}, "host", "OP", validation, "invhash", result, func(string, int) error { return nil }, func(domain.JobState, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("events = %d", len(events))
	}
	if len(result.Warnings) != 2 {
		t.Fatalf("warnings = %+v", result.Warnings)
	}
	if !strings.HasPrefix(result.Warnings[0], "parser linux-passwd on /var/log/passwd: ") {
		t.Fatalf("warning[0] = %q", result.Warnings[0])
	}
	if !strings.HasPrefix(result.Warnings[1], "/var/log/journal: ") {
		t.Fatalf("warning[1] = %q", result.Warnings[1])
	}
}

func TestCharIsParseCandidate(t *testing.T) {
	cases := []struct {
		name     string
		options  AnalyzeOptions
		artifact domain.ArtifactRecord
		want     bool
	}{
		{"non-collected", AnalyzeOptions{}, domain.ArtifactRecord{Status: "missing", ParserCandidates: []string{"linux-syslog"}}, false},
		{"collected with candidates", AnalyzeOptions{}, domain.ArtifactRecord{Status: "collected", ParserCandidates: []string{"linux-syslog"}}, true},
		{"collected no candidates no yara", AnalyzeOptions{}, domain.ArtifactRecord{Status: "collected"}, false},
		{"collected yara candidate path", AnalyzeOptions{YARAExecutable: "yara"}, domain.ArtifactRecord{Status: "collected", OriginalPath: "/tmp/x"}, true},
		{"collected non-yara path", AnalyzeOptions{YARAExecutable: "yara"}, domain.ArtifactRecord{Status: "collected", OriginalPath: "/safe/x.txt"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isParseCandidate(tc.options, tc.artifact); got != tc.want {
				t.Fatalf("isParseCandidate(%+v, %+v) = %v, want %v", tc.options, tc.artifact, got, tc.want)
			}
		})
	}
}
