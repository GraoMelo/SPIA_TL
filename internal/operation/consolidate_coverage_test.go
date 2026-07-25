package operation

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestConsolidateEmptyGenerationAndReuse(t *testing.T) {
	root := t.TempDir()
	manifest := Manifest{OperationID: "OP-CONSOLIDATE"}
	summary := Summary{Workspace: root, CreatedAtUTC: time.Now().UTC()}
	if err := consolidate(context.Background(), manifest, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Generation == "" {
		t.Fatal("generation was not set")
	}
	if !filepath.IsAbs(summary.Generation) {
		t.Fatalf("generation is not absolute: %q", summary.Generation)
	}
	reused := Summary{Workspace: root, CreatedAtUTC: summary.CreatedAtUTC}
	if err := consolidate(context.Background(), manifest, &reused); err != nil {
		t.Fatal(err)
	}
	if reused.Generation != summary.Generation {
		t.Fatalf("reused generation = %q, want %q", reused.Generation, summary.Generation)
	}
}
