package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
)

func TestAnalyzeTransitionFaults(t *testing.T) {
	stages := []domain.JobState{
		domain.JobPreflight,
		domain.JobValidating,
		domain.JobInventory,
		domain.JobParsing,
		domain.JobNormalizing,
		domain.JobFiltering,
		domain.JobEncoding,
		domain.JobCorrelating,
		domain.JobExporting,
		domain.JobComplete,
	}
	for _, stage := range stages {
		t.Run(string(stage), func(t *testing.T) {
			fault := errors.New("transition fault")
			_, err := Analyze(context.Background(), AnalyzeOptions{
				BundlePath:    makeHammerBundle(t),
				WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"),
				Config:        config.Default(),
				Fault: func(point string, _ int) error {
					if point == "before_"+string(stage) {
						return fault
					}
					return nil
				},
			})
			if !errors.Is(err, fault) {
				t.Fatalf("error = %v, want %v", err, fault)
			}
		})
	}
}
