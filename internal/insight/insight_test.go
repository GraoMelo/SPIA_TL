package insight

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestBuildNeedsReview(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("x", 3600))
	episodes := []domain.EpisodeRecord{{EpisodeID: "ep", EventIDs: []string{"b", "a"}, Rules: []string{"linux.root_remote_login"}, DeterministicScore: .7}}
	a, err := Build(context.Background(), episodes, now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(context.Background(), episodes, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 1 || a[0].Status != "needs_analyst_review" || a[0].Severity != "high" || a[0].InsightID != b[0].InsightID || a[0].CreatedAt.Location() != time.UTC {
		t.Fatalf("insight: %#v", a)
	}
}
