package controller

import (
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

func setupLayout(t *testing.T) workspace.Layout {
	t.Helper()
	meta := workspace.Metadata{OperationID: "op-test", JobID: "job-test"}
	layout, err := workspace.Create(filepath.Join(t.TempDir(), "operation"), meta)
	if err != nil {
		t.Fatal(err)
	}
	return layout
}

func TestControllerRejectsInvalidTransition(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	if err := ctrl.Transition(domain.JobComplete, "skip all"); err == nil {
		t.Fatal("expected invalid transition error")
	}
}

func TestControllerDoubleCloseIsSafe(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Close(); err != nil {
		t.Fatal("second close should be safe")
	}
}

func TestControllerClosedRefusesTransitions(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctrl.Close()
	if err := ctrl.Transition(domain.JobPreflight, "after close"); err == nil {
		t.Fatal("expected closed error")
	}
}

func TestControllerStateInitializesToCreated(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	if ctrl.State() != domain.JobCreated {
		t.Fatalf("expected CREATED, got %s", ctrl.State())
	}
}

func TestControllerTransitionsHappyPath(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	stages := []domain.JobState{domain.JobPreflight, domain.JobValidating, domain.JobInventory, domain.JobParsing, domain.JobNormalizing, domain.JobFiltering, domain.JobEncoding, domain.JobCorrelating, domain.JobExporting, domain.JobComplete}
	for _, stage := range stages {
		if err := ctrl.Transition(stage, "forward"); err != nil {
			t.Fatalf("transition to %s: %v", stage, err)
		}
	}
	if ctrl.State() != domain.JobComplete {
		t.Fatalf("expected COMPLETE, got %s", ctrl.State())
	}
}

func TestControllerPauseAndResume(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	if err := ctrl.Transition(domain.JobPreflight, "start"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Pause("pause for review"); err != nil {
		t.Fatal(err)
	}
	if ctrl.State() != domain.JobPaused {
		t.Fatalf("expected PAUSED, got %s", ctrl.State())
	}
	if err := ctrl.Resume("continue"); err != nil {
		t.Fatal(err)
	}
	if ctrl.State() != domain.JobPreflight {
		t.Fatalf("expected PREFLIGHT, got %s, resumeState=%s", ctrl.State(), ctrl.ResumeState())
	}
}

func TestControllerResumeRejectsWhenNotPaused(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	if err := ctrl.Resume("now"); err == nil {
		t.Fatal("expected resume error when not paused")
	}
}

func TestControllerContinueAfterCancel(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	if err := ctrl.Transition(domain.JobPreflight, "start"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobValidating, "validate"); err != nil {
		t.Fatal(err)
	}
	ctrl.RequestCancel()
	cancelled, err := ctrl.Checkpoint("user cancelled")
	if err != nil {
		t.Fatal(err)
	}
	if !cancelled {
		t.Fatal("expected checkpoint to commit cancellation")
	}
	if ctrl.State() != domain.JobCancelledSafe {
		t.Fatalf("expected CANCELLED_SAFE, got %s", ctrl.State())
	}
	if err := ctrl.Continue("retrying from saved state"); err != nil {
		t.Fatal(err)
	}
	if ctrl.State() != domain.JobValidating {
		t.Fatalf("expected VALIDATING, got %s", ctrl.State())
	}
}

func TestControllerInspectReloadsState(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobPreflight, "start"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobValidating, "validate"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobInventory, "inventory"); err != nil {
		t.Fatal(err)
	}
	state := ctrl.State()
	if state != domain.JobInventory {
		t.Fatalf("expected INVENTORY, got %s", state)
	}
	ctrl.Close()
	state, sequence, err := Inspect(layout)
	if err != nil {
		t.Fatal(err)
	}
	if state != domain.JobInventory {
		t.Fatalf("expected INVENTORY, got %s", state)
	}
	if sequence != 4 {
		t.Fatalf("expected sequence 4, got %d", sequence)
	}
}

func TestControllerCheckpointWithoutCancelDoesNothing(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	cancelled, err := ctrl.Checkpoint("no cancel")
	if err != nil {
		t.Fatal(err)
	}
	if cancelled {
		t.Fatal("expected no cancellation")
	}
}

func TestControllerInspectNoJournal(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "op-empty", JobID: "job-empty"}
	layout, err := workspace.Create(filepath.Join(dir, "operation"), meta)
	if err != nil {
		t.Fatal(err)
	}
	state, sequence, err := Inspect(layout)
	if err != nil {
		t.Fatal(err)
	}
	if state != "" || sequence != 0 {
		t.Fatalf("expected empty/0, got %s/%d", state, sequence)
	}
}

func TestControllerRejectsFutureAfterTerminal(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	if err := ctrl.Transition(domain.JobPreflight, "start"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobValidating, "validate"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobInventory, "inventory"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobParsing, "parse"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobNormalizing, "normalize"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobFiltering, "filter"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobEncoding, "encode"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobCorrelating, "correlate"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobExporting, "export"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobComplete, "done"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobPreflight, "again"); err == nil {
		t.Fatal("expected error after terminal state")
	}
}

func TestControllerResumeStateAccessor(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	ctrl.Transition(domain.JobPreflight, "start")
	ctrl.Transition(domain.JobValidating, "validate")
	ctrl.Pause("stop")
	if ctrl.ResumeState() != domain.JobValidating {
		t.Fatalf("expected resume VALIDATING, got %s", ctrl.ResumeState())
	}
}

func TestControllerAppendFailsAfterClose(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Transition(domain.JobPreflight, "late"); err == nil {
		t.Fatal("expected closed error")
	}
}
