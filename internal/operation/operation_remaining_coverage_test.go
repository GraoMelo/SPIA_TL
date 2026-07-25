package operation

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestAnalyzeReportsConsolidationFailure(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "bundle", "BUNDLE", "event\n")
	manifest := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion,
		OperationID:   "OP-CONSOLIDATE-FAIL",
		Bundles:       []Bundle{{BundleID: "BUNDLE", Path: bundle}},
		Policy:        Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	})
	original := evaluateRules
	evaluateRules = func(context.Context, []domain.EventRecord) ([]domain.FilterDecision, error) {
		return nil, errors.New("rules failure")
	}
	t.Cleanup(func() { evaluateRules = original })
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifest, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err == nil || summary.State != "FAILED" {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
}
