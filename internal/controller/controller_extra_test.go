package controller

import (
	"os"
	"testing"
	"time"
)

func TestControllerOpenFailsOnCorruptTransitions(t *testing.T) {
	layout := setupLayout(t)
	ctrl, err := Open(layout, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := ctrl.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.Transitions, []byte("{invalid}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = Open(layout, time.Hour)
	if err == nil {
		t.Fatal("expected error from corrupt transitions file")
	}
}
