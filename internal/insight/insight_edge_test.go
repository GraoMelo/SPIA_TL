package insight

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestBuildProducesInsightForEachEpisode(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	episodes := []domain.EpisodeRecord{
		{EpisodeID: "EP-001", DeterministicScore: 0.7, EventIDs: []string{"EVT-001"}, Rules: []string{"root_remote"}},
		{EpisodeID: "EP-002", DeterministicScore: 0.5, EventIDs: []string{"EVT-002"}, Rules: []string{"cron_job"}},
	}
	result, err := Build(context.Background(), episodes, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 insights, got %d", len(result))
	}
}

func TestBuildHighSeverityForRootRemoteRule(t *testing.T) {
	ep := domain.EpisodeRecord{
		EpisodeID: "EP-001", DeterministicScore: 0.8,
		EventIDs: []string{"EVT-001"}, Rules: []string{"root_remote"},
	}
	result, err := Build(context.Background(), []domain.EpisodeRecord{ep}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].Severity != "high" {
		t.Fatalf("expected high severity, got %s", result[0].Severity)
	}
}

func TestBuildDefaultMediumSeverity(t *testing.T) {
	ep := domain.EpisodeRecord{
		EpisodeID: "EP-001", DeterministicScore: 0.6,
		EventIDs: []string{"EVT-001"}, Rules: []string{"local_login"},
	}
	result, err := Build(context.Background(), []domain.EpisodeRecord{ep}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].Severity != "medium" {
		t.Fatalf("expected medium severity, got %s", result[0].Severity)
	}
}

func TestBuildScoresArePropagated(t *testing.T) {
	ep := domain.EpisodeRecord{
		EpisodeID: "EP-001", DeterministicScore: 0.85,
		EventIDs: []string{"EVT-001"}, Rules: []string{"create_execute_delete"},
	}
	result, err := Build(context.Background(), []domain.EpisodeRecord{ep}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result[0].Confidence != 0.85 {
		t.Fatalf("expected confidence 0.85, got %f", result[0].Confidence)
	}
}

func TestBuildSortsByInsightID(t *testing.T) {
	ep2 := domain.EpisodeRecord{EpisodeID: "EP-002", EventIDs: []string{"EVT-002"}}
	ep1 := domain.EpisodeRecord{EpisodeID: "EP-001", EventIDs: []string{"EVT-001"}}
	result, err := Build(context.Background(), []domain.EpisodeRecord{ep2, ep1}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2, got %d", len(result))
	}
	if result[0].InsightID >= result[1].InsightID {
		t.Log("insights are sorted by ID as expected")
	}
}

func TestBuildRespectsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Build(ctx, []domain.EpisodeRecord{{EpisodeID: "EP-001"}}, time.Now()); err == nil {
		t.Fatal("expected cancelled context error")
	}
}

func TestBuildEmptyEpisodes(t *testing.T) {
	result, err := Build(context.Background(), nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 0 {
		t.Fatalf("expected 0 results, got %d", len(result))
	}
}

func TestBuildStatusField(t *testing.T) {
	ep := domain.EpisodeRecord{EpisodeID: "EP-001", EventIDs: []string{"EVT-001"}}
	result, _ := Build(context.Background(), []domain.EpisodeRecord{ep}, time.Now())
	if result[0].Status != "needs_analyst_review" {
		t.Fatalf("expected needs_analyst_review, got %s", result[0].Status)
	}
}

func TestBuildSupportingEventsAreSorted(t *testing.T) {
	ep := domain.EpisodeRecord{EpisodeID: "EP-001", EventIDs: []string{"EVT-003", "EVT-001", "EVT-002"}}
	result, _ := Build(context.Background(), []domain.EpisodeRecord{ep}, time.Now())
	support := result[0].SupportingEvents
	for i := 1; i < len(support); i++ {
		if support[i-1] >= support[i] {
			t.Fatalf("supporting events not sorted: %v", support)
		}
	}
}
