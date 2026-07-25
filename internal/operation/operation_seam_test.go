package operation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/correlation"
	"github.com/armorking/sepia/internal/domain"
	sepiaexport "github.com/armorking/sepia/internal/export"
)

func TestConsolidateBoundaryFailures(t *testing.T) {
	originalMkdirAll, originalMkdirTemp, originalRename := operationMkdirAll, operationMkdirTemp, operationRename
	originalRules, originalEpisodes, originalInsights, originalExports := evaluateRules, buildEpisodes, buildInsights, writeExports
	t.Cleanup(func() {
		operationMkdirAll, operationMkdirTemp, operationRename = originalMkdirAll, originalMkdirTemp, originalRename
		evaluateRules, buildEpisodes, buildInsights, writeExports = originalRules, originalEpisodes, originalInsights, originalExports
	})
	fail := errors.New("injected failure")
	run := func(t *testing.T) error {
		t.Helper()
		summary := Summary{Workspace: t.TempDir(), CreatedAtUTC: time.Now().UTC()}
		return consolidate(context.Background(), Manifest{OperationID: "OP-SEAM"}, &summary)
	}
	t.Run("rules", func(t *testing.T) {
		evaluateRules = func(context.Context, []domain.EventRecord) ([]domain.FilterDecision, error) { return nil, fail }
		if !errors.Is(run(t), fail) {
			t.Fatal("expected rules failure")
		}
		evaluateRules = originalRules
	})
	t.Run("episodes", func(t *testing.T) {
		buildEpisodes = func(context.Context, []domain.EventRecord, []domain.FilterDecision, correlation.Options) ([]domain.EpisodeRecord, error) {
			return nil, fail
		}
		if !errors.Is(run(t), fail) {
			t.Fatal("expected episode failure")
		}
		buildEpisodes = originalEpisodes
	})
	t.Run("insights", func(t *testing.T) {
		buildInsights = func(context.Context, []domain.EpisodeRecord, time.Time) ([]domain.InsightRecord, error) {
			return nil, fail
		}
		if !errors.Is(run(t), fail) {
			t.Fatal("expected insight failure")
		}
		buildInsights = originalInsights
	})
	t.Run("mkdir", func(t *testing.T) {
		operationMkdirAll = func(string, os.FileMode) error { return fail }
		if !errors.Is(run(t), fail) {
			t.Fatal("expected mkdir failure")
		}
		operationMkdirAll = originalMkdirAll
	})
	t.Run("mktemp", func(t *testing.T) {
		operationMkdirTemp = func(string, string) (string, error) { return "", fail }
		if !errors.Is(run(t), fail) {
			t.Fatal("expected mktemp failure")
		}
		operationMkdirTemp = originalMkdirTemp
	})
	t.Run("exports", func(t *testing.T) {
		writeExports = func(sepiaexport.Config, sepiaexport.Dataset) (sepiaexport.Result, error) {
			return sepiaexport.Result{}, fail
		}
		if !errors.Is(run(t), fail) {
			t.Fatal("expected export failure")
		}
		writeExports = originalExports
	})
	t.Run("rename", func(t *testing.T) {
		operationRename = func(string, string) error { return fail }
		if !errors.Is(run(t), fail) {
			t.Fatal("expected rename failure")
		}
		operationRename = originalRename
	})
}

func TestAnalyzeMkdirAllFailureSeam(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "bundle", "BUNDLE", "event\n")
	path := writeManifest(t, base, Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP-MKDIR", Bundles: []Bundle{{Path: bundle}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}})
	original := operationMkdirAll
	operationMkdirAll = func(string, os.FileMode) error { return errors.New("mkdir failure") }
	t.Cleanup(func() { operationMkdirAll = original })
	if _, err := Analyze(context.Background(), Options{ManifestPath: path, WorkspaceRoot: filepath.Join(base, "workspace")}); err == nil {
		t.Fatal("expected mkdir failure")
	}
}
