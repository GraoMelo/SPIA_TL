package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

func TestRunInspectWithJSONOutput(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-INSPECT", JobID: "JOB-INSPECT", SepiaVersion: "test"}
	if _, err := workspace.Create(dir, meta); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"inspect", "--workspace", dir, "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "OP-INSPECT") {
		t.Fatalf("expected OP-INSPECT in output, got %s", stdout.String())
	}
}

func TestRunValidateRejectsMissingBundle(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"validate", "--bundle", "/nonexistent"}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected failure, got %d", code)
	}
}

func TestRunSearchWithNoResults(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	evt := domain.EventRecord{EventID: "EVT-001", Description: "unique event"}
	data, _ := json.Marshal(evt)
	if err := os.WriteFile(filepath.Join(stage, "part-000000-test.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"search", "--workspace", dir, "--query", "nonexistent"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "0 results") {
		t.Fatalf("expected 0 results, got %s", stdout.String())
	}
}

func TestRunSearchWithMatches(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	evt := domain.EventRecord{EventID: "EVT-001", Description: "ssh connection from 10.0.0.1"}
	data, _ := json.Marshal(evt)
	if err := os.WriteFile(filepath.Join(stage, "part-000000-test.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"search", "--workspace", dir, "--query", "ssh", "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	var result struct {
		Total  int                  `json:"total"`
		Events []domain.EventRecord `json:"events"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 {
		t.Fatalf("expected 1 result, got %d", result.Total)
	}
}

func TestRunSearchWithPagination(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		evt := domain.EventRecord{EventID: "EVT-00" + string(rune('0'+i)), Description: "test event"}
		data, _ := json.Marshal(evt)
		if err := os.WriteFile(filepath.Join(stage, "part-000"+string(rune('0'+i))+"-test.jsonl"), append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"search", "--workspace", dir, "--offset", "0", "--limit", "2", "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	var result struct {
		Total  int                  `json:"total"`
		Offset int                  `json:"offset"`
		Events []domain.EventRecord `json:"events"`
	}
	json.Unmarshal(stdout.Bytes(), &result)
	if len(result.Events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(result.Events))
	}
}

func TestRunExportOnEmptyWorkspace(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"export", "--workspace", dir}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected failure, got %d", code)
	}
}

func TestRunResumeDryRun(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-RESUME", JobID: "JOB-RESUME", SepiaVersion: "test"}
	if _, err := workspace.Create(dir, meta); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"resume", "--workspace", dir, "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	var result resumeResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Message, "inspection") {
		t.Fatalf("expected inspection in message, got %s", result.Message)
	}
}

func TestRunStatusReturnsState(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-STATUS", JobID: "JOB-STATUS", SepiaVersion: "test"}
	if _, err := workspace.Create(dir, meta); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"status", "--workspace", dir}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "OP-STATUS") {
		t.Fatalf("expected OP-STATUS, got %s", stdout.String())
	}
}

func TestRunHelpReturnsOK(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"help"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
}

func TestRunDashHelpReturnsOK(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"-h"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
}

func TestRunAnalyzeOperationWithInvalidManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"analyze-operation", "--manifest", "/nonexistent/manifest.json", "--workspace", t.TempDir()}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected failure, got %d", code)
	}
}

func TestRunValidateWithHammerDirectory(t *testing.T) {
	dir := t.TempDir()
	manifest := map[string]any{
		"version": "1.0", "case_id": "CASE-HAMMER", "bundle_id": "HAMMER-TEST",
		"profile": "test", "resource_intensity": "low",
		"collection_summary": map[string]any{"total_artifacts": 1, "total_bytes": 10, "families": []string{}},
	}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"validate", "--bundle", dir, "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "untrusted") {
		t.Log("Hammer validation output: ", stdout.String())
	}
}

func TestRunInventoryWithHammer(t *testing.T) {
	dir := t.TempDir()
	manifest := map[string]any{
		"version": "1.0", "case_id": "CASE-INV", "bundle_id": "HAMMER-INV",
		"profile": "test", "resource_intensity": "low",
		"collection_summary": map[string]any{"total_artifacts": 1, "total_bytes": 10, "families": []string{}},
		"artifacts":          []map[string]any{{"artifact_id": "ART-001", "path": "file.txt", "family": "syslog"}},
	}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"inventory", "--bundle", dir, "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
}

func TestRunRecoverOnEmptyWorkspace(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"recover", "--workspace", dir}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected failure, got %d", code)
	}
}

func TestRunExportWithValidWorkspace(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-EXPORT", JobID: "JOB-EXPORT", SepiaVersion: "test"}
	if _, err := workspace.Create(dir, meta); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	evt := domain.EventRecord{EventID: "EVT-001", Description: "export test"}
	data, _ := json.Marshal(evt)
	if err := os.WriteFile(filepath.Join(stage, "part-000000-test.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	insightDir := filepath.Join(dir, "data", "insights")
	if err := os.MkdirAll(insightDir, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"export", "--workspace", dir, "--output", filepath.Join(dir, "my-exports")}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr=%s", code, stderr.String())
	}
}

func TestRunSearchWithInvalidArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"search", "--limit", "0"}, &stdout, &stderr)
	if code != exitUsage {
		t.Fatalf("expected usage error, got %d", code)
	}
}

func TestRunAnalyzeMissingBundle(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"analyze", "--workspace", t.TempDir()}, &stdout, &stderr)
	if code != exitUsage {
		t.Fatalf("expected usage error, got %d", code)
	}
}

func TestRunAnalyzeOperationMissingManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"analyze-operation", "--workspace", t.TempDir()}, &stdout, &stderr)
	if code != exitUsage {
		t.Fatalf("expected usage error, got %d", code)
	}
}

func TestCommandLineOutputsJSON(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-JSON", JobID: "JOB-JSON", SepiaVersion: "test"}
	if _, err := workspace.Create(dir, meta); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"inspect", "--workspace", dir, "--json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code %d", code)
	}
	var data map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &data); err != nil {
		t.Fatalf("expected valid JSON, got error: %v, output: %s", err, stdout.String())
	}
}

func TestAssessResumeSafe(t *testing.T) {
	safe, msg := assessResume(domain.JobParsing, 0)
	if !safe {
		t.Fatalf("expected safe, got message: %s", msg)
	}
}

func TestAssessResumeWithIssues(t *testing.T) {
	safe, msg := assessResume(domain.JobParsing, 1)
	if safe {
		t.Fatalf("expected not safe, got message: %s", msg)
	}
}
