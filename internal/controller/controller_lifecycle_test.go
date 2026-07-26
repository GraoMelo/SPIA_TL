package controller

import (
	"os"
	"testing"

	"github.com/armorking/sepia/internal/workspace"
)

func TestControllerContinueWhenClosed(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctrl.Close()
	err = ctrl.Continue("anything")
	if err == nil {
		t.Fatal("expected error for closed controller")
	}
}

func TestControllerContinueNotResumable(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	err = ctrl.Continue("resume")
	if err == nil {
		t.Fatal("expected error for non-resumable state")
	}
}

func TestControllerLoadCorruptJournal(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctrl.Close()
	if err := os.WriteFile(layout.Transitions, []byte("not valid json\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err = Inspect(layout)
	if err == nil {
		t.Fatal("expected error from corrupt journal")
	}
}

func TestControllerOpenWithAcquiredLock(t *testing.T) {
	layout := setupLayout(t)
	_, err := workspace.AcquireLock(layout.Lock, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Open(layout, 0)
	if err == nil {
		t.Fatal("expected error when lock is held")
	}
}
