package correlation

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestEpisodesAvoidOverMerge(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	later := base.Add(time.Hour)
	events := []domain.EventRecord{{EventID: "a", HostID: "h", User: "root", TimestampUTC: &base}, {EventID: "b", HostID: "h", User: "root", TimestampUTC: &later}, {EventID: "c", HostID: "other", User: "root", TimestampUTC: &base}}
	decisions := []domain.FilterDecision{{EventID: "a", Selected: true, RuleIDs: []string{"r"}}, {EventID: "b", Selected: true, RuleIDs: []string{"r"}}, {EventID: "c", Selected: true, RuleIDs: []string{"r"}}}
	one, err := Episodes(context.Background(), events, decisions, Options{MaxGap: 10 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	two, err := Episodes(context.Background(), events, decisions, Options{MaxGap: 10 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 3 || one[0].EpisodeID != two[0].EpisodeID {
		t.Fatalf("episodes: %#v", one)
	}
}
