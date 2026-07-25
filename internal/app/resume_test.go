package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/controller"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

func TestAnalyzeResumesFaultsWithoutDuplicateIDs(t *testing.T) {
	tests := []struct {
		name  string
		point string
		at    int
	}{
		{"after inventory", "after_inventory", 0},
		{"during normalization", "during_normalization", 1},
		{"partial export", "export_partial", 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			bundlePath := makeHammerBundle(t)
			root := filepath.Join(t.TempDir(), "operation")
			cfg := config.Default()
			cfg.JSONLFragmentRecords = 1
			injected := false
			_, err := Analyze(context.Background(), AnalyzeOptions{
				BundlePath: bundlePath, WorkspaceRoot: root, Config: cfg,
				Fault: func(point string, current int) error {
					if !injected && point == test.point && (test.at == 0 || current == test.at) {
						injected = true
						return context.Canceled
					}
					return nil
				},
			})
			if !errors.Is(err, context.Canceled) || !injected {
				t.Fatalf("fault result = %v, injected=%v", err, injected)
			}
			layout, _, err := workspace.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			state, _, err := controller.Inspect(layout)
			if err != nil || state != domain.JobCancelledSafe {
				t.Fatalf("state after fault = %s, err=%v", state, err)
			}

			result, err := Analyze(context.Background(), AnalyzeOptions{WorkspaceRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			state, _, err = controller.Inspect(layout)
			if err != nil || state != domain.JobComplete {
				t.Fatalf("state after resume = %s, err=%v", state, err)
			}
			events, err := LoadRecords[domain.EventRecord](root, "events")
			if err != nil {
				t.Fatal(err)
			}
			ids := make(map[string]bool, len(events))
			for _, event := range events {
				if ids[event.EventID] {
					t.Fatalf("duplicate event ID %s", event.EventID)
				}
				ids[event.EventID] = true
			}
			if len(events) != result.Events || len(events) < 2 {
				t.Fatalf("events=%d result=%d", len(events), result.Events)
			}
			second, err := Analyze(context.Background(), AnalyzeOptions{WorkspaceRoot: root})
			if err != nil || second.Events != result.Events {
				t.Fatalf("completed reentry: events=%d err=%v", second.Events, err)
			}
		})
	}
}

func makeHammerBundle(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "hammer")
	if err := os.MkdirAll(filepath.Join(root, "rootfs", "var", "log"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":"1.0","case_id":"CASE-RESUME","profile":"test","resource_intensity":"low","bundle_id":"HAMMER-RESUME","collection_summary":{"total_artifacts":1,"total_bytes":120,"families":[]}}`
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	syslog := "Jul 24 12:00:00 host sshd[10]: accepted login for alice\nJul 24 12:01:00 host sudo[11]: alice ran id\n"
	if err := os.WriteFile(filepath.Join(root, "rootfs", "var", "log", "syslog"), []byte(syslog), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}
