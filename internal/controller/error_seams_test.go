package controller

import (
	"errors"
	"os"
	"testing"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

func TestControllerFilesystemErrors(t *testing.T) {
	boom := errors.New("boom")
	originalOpen, originalReader := openTransitionJournal, openTransitionReader
	originalMarshal, originalWrite, originalSync := marshalTransition, writeTransition, syncTransition
	originalClose, originalRelease := closeTransition, releaseLock
	t.Cleanup(func() {
		openTransitionJournal, openTransitionReader = originalOpen, originalReader
		marshalTransition, writeTransition, syncTransition = originalMarshal, originalWrite, originalSync
		closeTransition, releaseLock = originalClose, originalRelease
	})
	layout := setupLayout(t)
	openTransitionJournal = func(string, int, os.FileMode) (*os.File, error) { return nil, boom }
	if _, err := Open(layout, 0); !errors.Is(err, boom) {
		t.Fatalf("Open error = %v", err)
	}
	openTransitionJournal = originalOpen
	marshalTransition = func(any) ([]byte, error) { return nil, boom }
	if _, err := Open(layout, 0); !errors.Is(err, boom) {
		t.Fatalf("initial append error = %v", err)
	}
	marshalTransition = originalMarshal
	ctrl, err := Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	writeTransition = func(*os.File, []byte) (int, error) { return 0, boom }
	if err := ctrl.Transition(domain.JobPreflight, "write"); !errors.Is(err, boom) {
		t.Fatalf("write error = %v", err)
	}
	writeTransition = originalWrite
	syncTransition = func(*os.File) error { return boom }
	if err := ctrl.Transition(domain.JobPreflight, "sync"); !errors.Is(err, boom) {
		t.Fatalf("sync error = %v", err)
	}
	syncTransition = originalSync
	ctrl.RequestCancel()
	writeTransition = func(*os.File, []byte) (int, error) { return 0, boom }
	if _, err := ctrl.Checkpoint("cancel"); !errors.Is(err, boom) {
		t.Fatalf("checkpoint error = %v", err)
	}
	writeTransition = originalWrite
	closeTransition = func(*os.File) error { return boom }
	releaseLock = func(*workspace.Lock) error { return boom }
	if err := ctrl.Close(); !errors.Is(err, boom) {
		t.Fatalf("Close error = %v", err)
	}
	closeTransition, releaseLock = originalClose, originalRelease
	if err := ctrl.file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.lock.Release(); err != nil {
		t.Fatal(err)
	}
	ctrl, err = Open(layout, 0)
	if err != nil {
		t.Fatal(err)
	}
	releaseLock = func(*workspace.Lock) error { return boom }
	if err := ctrl.Close(); !errors.Is(err, boom) {
		t.Fatalf("release error = %v", err)
	}
	openTransitionReader = func(string) (*os.File, error) { return nil, boom }
	if _, _, err := Inspect(layout); !errors.Is(err, boom) {
		t.Fatalf("Inspect error = %v", err)
	}
}
