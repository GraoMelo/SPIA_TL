package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

func TestRunHelpContainsSubcommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"help"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	for _, cmd := range []string{"inspect", "validate", "inventory", "analyze", "analyze-operation", "status", "search", "export", "recover", "resume"} {
		if !strings.Contains(stdout.String(), cmd) {
			t.Fatalf("expected help output to contain %q, got: %s", cmd, stdout.String())
		}
	}
}

func TestRunDashHelpContainsSubcommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"-h"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "inspect") {
		t.Fatalf("expected help output to contain 'inspect', got: %s", stdout.String())
	}
}

func TestRunHelpFlagContainsSubcommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--help"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "inspect") {
		t.Fatalf("expected help output to contain 'inspect', got: %s", stdout.String())
	}
}

func TestRunSearchHumanOutput(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	evt := domain.EventRecord{EventID: "EVT-001", HostID: "host1", EventType: "connection", Description: "ssh login from 10.0.0.1"}
	data, _ := json.Marshal(evt)
	if err := os.WriteFile(filepath.Join(stage, "part-000000-test.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"search", "--workspace", dir, "--query", "ssh"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "ssh login") {
		t.Fatalf("expected event description in output, got: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "showing 1 of 1 results") {
		t.Fatalf("expected summary line, got: %s", stdout.String())
	}
}

func TestRunRecoverRemovesTempFiles(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-RECOVER", JobID: "JOB-RECOVER", SepiaVersion: "test"}
	if _, err := workspace.Create(dir, meta); err != nil {
		t.Fatal(err)
	}
	tmpFile := filepath.Join(dir, "data", "events", "part-000000.tmp")
	if err := os.MkdirAll(filepath.Dir(tmpFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmpFile, []byte("{\"invalid}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	validFile := filepath.Join(dir, "data", "events", "part-000000.jsonl")
	if err := os.WriteFile(validFile, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"recover", "--workspace", dir, "--dry-run=false", "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	if _, err := os.Stat(tmpFile); !os.IsNotExist(err) {
		t.Fatalf("expected temp file to be removed, but it still exists")
	}
	var result map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("expected valid JSON, got error: %v, output: %s", err, stdout.String())
	}
}

func TestRunResumeWithExecuteOnComplete(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-RESUME-X", JobID: "JOB-RESUME-X", SepiaVersion: "test"}
	layout, err := workspace.Create(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	writeTransitionJournal(t, layout, []stateStep{
		{to: domain.JobCreated, reason: "init"},
		{from: domain.JobCreated, to: domain.JobPreflight, reason: "preflight"},
		{from: domain.JobPreflight, to: domain.JobValidating, reason: "validate"},
		{from: domain.JobValidating, to: domain.JobInventory, reason: "inventory"},
		{from: domain.JobInventory, to: domain.JobParsing, reason: "parse"},
		{from: domain.JobParsing, to: domain.JobNormalizing, reason: "normalize"},
		{from: domain.JobNormalizing, to: domain.JobFiltering, reason: "filter"},
		{from: domain.JobFiltering, to: domain.JobEncoding, reason: "encode"},
		{from: domain.JobEncoding, to: domain.JobCorrelating, reason: "correlate"},
		{from: domain.JobCorrelating, to: domain.JobExporting, reason: "export"},
		{from: domain.JobExporting, to: domain.JobComplete, reason: "complete"},
	})
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"resume", "--workspace", dir, "--execute", "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	var result resumeResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("expected valid JSON, got error: %v, output: %s", err, stdout.String())
	}
	if result.Safe {
		t.Fatalf("expected safe=false for completed job, got safe=%v", result.Safe)
	}
	if !strings.Contains(result.Message, "COMPLETE") {
		t.Fatalf("expected COMPLETE in message, got: %s", result.Message)
	}
}

func TestRunResumeWithExecuteFailsWhenMissingBundle(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-RESUME-PAUSED", JobID: "JOB-RESUME-PAUSED", SepiaVersion: "test"}
	layout, err := workspace.Create(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	writeTransitionJournal(t, layout, []stateStep{
		{to: domain.JobCreated, reason: "init"},
		{from: domain.JobCreated, to: domain.JobPreflight, reason: "preflight"},
		{from: domain.JobPreflight, to: domain.JobPaused, reason: "paused"},
	})
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"resume", "--workspace", dir, "--execute", "--json"}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected failure, got %d; stderr=%s", code, stderr.String())
	}
}

func TestRunExportDefaultOutputDir(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-EXPORT-DEF", JobID: "JOB-EXPORT-DEF", SepiaVersion: "test"}
	if _, err := workspace.Create(dir, meta); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	evt := domain.EventRecord{EventID: "EVT-001", Description: "export default dir"}
	data, _ := json.Marshal(evt)
	if err := os.WriteFile(filepath.Join(stage, "part-000000-test.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	insightDir := filepath.Join(dir, "data", "insights")
	if err := os.MkdirAll(insightDir, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"export", "--workspace", dir}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	exportsDir := filepath.Join(dir, "exports")
	if _, err := os.Stat(exportsDir); os.IsNotExist(err) {
		t.Fatalf("expected exports directory to exist at %s", exportsDir)
	}
	if !strings.Contains(stdout.String(), "exported") {
		t.Fatalf("expected exported message, got: %s", stdout.String())
	}
}

func TestRunInspectOnMissingWorkspace(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"inspect", "--workspace", filepath.Join(t.TempDir(), "nonexistent")}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected failure, got %d", code)
	}
}

func TestRunExportOnMissingWorkspace(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"export", "--workspace", filepath.Join(t.TempDir(), "nonexistent")}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected failure, got %d", code)
	}
}

func TestRunAnalyzeOperationProgressJSONL(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"analyze-operation", "--manifest", "/nonexistent/manifest.json", "--workspace", t.TempDir(), "--progress-jsonl"}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected failure, got %d", code)
	}
}

type stateStep struct {
	from   domain.JobState
	to     domain.JobState
	reason string
}

func writeTransitionJournal(t testing.TB, layout workspace.Layout, steps []stateStep) {
	t.Helper()
	transitions := filepath.Join(layout.State, "transitions.jsonl")
	if err := os.MkdirAll(filepath.Dir(transitions), 0o700); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for i, step := range steps {
		rec := map[string]any{
			"transition_id": "tid-" + itoa(i+1),
			"sequence":      i + 1,
			"to":            step.to,
			"reason":        step.reason,
			"at_utc":        time.Now().UTC(),
		}
		if step.from != "" {
			rec["from"] = step.from
		}
		_ = enc.Encode(rec)
	}
	if err := os.WriteFile(transitions, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
