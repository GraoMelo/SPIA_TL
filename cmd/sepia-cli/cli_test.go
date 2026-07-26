package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestPageBounds(t *testing.T) {
	values := []int{1, 2, 3, 4}
	got := page(values, 2, 10)
	if len(got) != 2 || got[0] != 3 || len(page(values, 9, 2)) != 0 {
		t.Fatalf("unexpected pages: %v", got)
	}
}

func TestAssessResumeSafetyRequiresResumableCleanAudit(t *testing.T) {
	safe, message := assessResume(domain.JobComplete, 0)
	if safe || message == "" {
		t.Fatalf("safe=%v message=%q", safe, message)
	}
	safe, message = assessResume(domain.JobParsing, 2)
	if safe || message == "" {
		t.Fatalf("safe=%v message=%q", safe, message)
	}
	safe, message = assessResume(domain.JobCancelledSafe, 0)
	if !safe || message == "" {
		t.Fatalf("safe=%v message=%q", safe, message)
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"unknown"}, &stdout, &stderr); code != exitUsage {
		t.Fatalf("exit code = %d, stderr=%q", code, stderr.String())
	}
}

func TestAnalyzeOperationAllowsManifestWorkspace(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"analyze-operation", "--manifest", "missing.json"}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("exit code = %d, want operational failure; stderr=%q", code, stderr.String())
	}
}
