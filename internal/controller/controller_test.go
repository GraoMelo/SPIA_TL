package controller

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

func TestTransitionsPauseResumeCancelAndReload(t *testing.T) {
	layout, err := workspace.Create(filepath.Join(t.TempDir(), "operation"), workspace.Metadata{OperationID: "op-1", JobID: "job-1"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Open(layout, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Transition(domain.JobPreflight, "start"); err != nil {
		t.Fatal(err)
	}
	if err := c.Transition(domain.JobInventory, "skip"); err == nil {
		t.Fatal("invalid transition was accepted")
	}
	if err := c.Pause("operator"); err != nil {
		t.Fatal(err)
	}
	if err := c.Resume("continue"); err != nil {
		t.Fatal(err)
	}
	c.RequestCancel()
	if c.State() != domain.JobPreflight {
		t.Fatal("cancel request changed state before safe checkpoint")
	}
	cancelled, err := c.Checkpoint("output flushed")
	if err != nil || !cancelled || c.State() != domain.JobCancelledSafe {
		t.Fatalf("safe cancellation failed: cancelled=%v state=%s err=%v", cancelled, c.State(), err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Open(layout, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.State() != domain.JobCancelledSafe {
		t.Fatalf("reloaded state = %s", reloaded.State())
	}
	if reloaded.ResumeState() != domain.JobPreflight {
		t.Fatalf("cancel resume state = %s", reloaded.ResumeState())
	}
	if err := reloaded.Continue("resume cancelled job"); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.Close(); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(layout.Transitions)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	sequence := int64(0)
	for scanner.Scan() {
		var transition Transition
		if err := json.Unmarshal(scanner.Bytes(), &transition); err != nil {
			t.Fatalf("journal is not valid JSONL: %v", err)
		}
		sequence++
		if transition.Sequence != sequence {
			t.Fatalf("non-contiguous sequence %d", transition.Sequence)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if sequence != 6 {
		t.Fatalf("got %d durable transitions, want 6", sequence)
	}
}

func TestRecoverableFailureResumesPreviousStage(t *testing.T) {
	layout, err := workspace.Create(filepath.Join(t.TempDir(), "operation"), workspace.Metadata{OperationID: "op-2", JobID: "job-2"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Open(layout, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Transition(domain.JobPreflight, "start"); err != nil {
		t.Fatal(err)
	}
	if err := c.Transition(domain.JobFailedRecoverable, "temporary failure"); err != nil {
		t.Fatal(err)
	}
	if err := c.Transition(domain.JobPreflight, "recovered"); err != nil {
		t.Fatal(err)
	}
}
