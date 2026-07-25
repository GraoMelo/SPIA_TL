//go:build fyne

package ui

import (
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestStageProgress(t *testing.T) {
	cases := []struct {
		state domain.JobState
		want  float64
	}{
		{domain.JobPreflight, 0.1},
		{domain.JobComplete, 1.0},
		{domain.JobValidating, 0.2},
		{domain.JobInventory, 0.3},
		{domain.JobParsing, 0.4},
		{domain.JobNormalizing, 0.5},
		{domain.JobFiltering, 0.6},
		{domain.JobEncoding, 0.7},
		{domain.JobCorrelating, 0.8},
		{domain.JobExporting, 0.9},
		{domain.JobCreated, 0},
		{domain.JobPaused, 0},
	}
	for _, c := range cases {
		got := stageProgress(c.state)
		if got != c.want {
			t.Errorf("stageProgress(%s) = %f, want %f", c.state, got, c.want)
		}
	}
}
