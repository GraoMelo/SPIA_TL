package controller

import (
	"os"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestLoadRejectsCorruptJournals(t *testing.T) {
	for _, journal := range []string{
		"not-json\n",
		`{"sequence":2,"to":"CREATED"}` + "\n",
		`{"sequence":1,"to":"PREFLIGHT"}` + "\n",
		`{"sequence":1,"to":"CREATED"}` + "\n" + `{"sequence":2,"from":"CREATED","to":"COMPLETE"}` + "\n",
	} {
		layout := setupLayout(t)
		if err := os.WriteFile(layout.Transitions, []byte(journal), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Inspect(layout); err == nil {
			t.Fatalf("expected error for %q", journal)
		}
	}
}

func TestLoadRejectsOversizedJournalLine(t *testing.T) {
	layout := setupLayout(t)
	if err := os.WriteFile(layout.Transitions, []byte(strings.Repeat("x", 1024*1024+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Inspect(layout); err == nil {
		t.Fatal("expected scanner error")
	}
}

func TestCheckpointAfterTerminalAndResumeClosed(t *testing.T) {
	layout := setupLayout(t)
	c := &Controller{layout: layout, state: domain.JobComplete, cancelRequested: true}
	if cancelled, err := c.Checkpoint("ignored"); err != nil || cancelled {
		t.Fatalf("Checkpoint = %v, %v", cancelled, err)
	}
	c.closed = true
	if err := c.Resume("closed"); err == nil {
		t.Fatal("expected closed resume error")
	}
}

func TestValidTransitionFromEmptyState(t *testing.T) {
	if !validTransition("", domain.JobCreated, "") {
		t.Fatal("CREATED must be valid from an empty journal")
	}
}
