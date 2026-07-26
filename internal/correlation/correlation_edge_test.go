package correlation

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestEpisodesProducesNoEpisodesWithoutDecisions(t *testing.T) {
	events := []domain.EventRecord{{EventID: "EVT-001"}}
	result, err := Episodes(context.Background(), events, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 0 {
		t.Fatalf("expected 0 episodes, got %d", len(result))
	}
}

func TestEpisodesProducesEpisodesForSelectedEvents(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	events := []domain.EventRecord{
		{EventID: "EVT-001", HostID: "HOST-A", User: "alice", TimestampUTC: &now},
		{EventID: "EVT-002", HostID: "HOST-A", User: "alice", TimestampUTC: &now},
	}
	decisions := []domain.FilterDecision{
		{EventID: "EVT-001", Selected: true, RuleIDs: []string{"rule-1"}},
		{EventID: "EVT-002", Selected: true, RuleIDs: []string{"rule-1"}},
	}
	result, err := Episodes(context.Background(), events, decisions, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 episode, got %d", len(result))
	}
	if len(result[0].EventIDs) != 2 {
		t.Fatalf("expected 2 event IDs, got %d", len(result[0].EventIDs))
	}
}

func TestEpisodesSeparatesByHost(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	events := []domain.EventRecord{
		{EventID: "EVT-001", HostID: "HOST-A", User: "alice", TimestampUTC: &now},
		{EventID: "EVT-002", HostID: "HOST-B", User: "alice", TimestampUTC: &now},
	}
	decisions := []domain.FilterDecision{
		{EventID: "EVT-001", Selected: true, RuleIDs: []string{"rule-1"}},
		{EventID: "EVT-002", Selected: true, RuleIDs: []string{"rule-1"}},
	}
	result, err := Episodes(context.Background(), events, decisions, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 episodes, got %d", len(result))
	}
}

func TestEpisodesSeparatesByTimeGap(t *testing.T) {
	t1 := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 24, 13, 0, 0, 0, time.UTC)
	events := []domain.EventRecord{
		{EventID: "EVT-001", HostID: "HOST-A", User: "alice", TimestampUTC: &t1},
		{EventID: "EVT-002", HostID: "HOST-A", User: "alice", TimestampUTC: &t2},
	}
	decisions := []domain.FilterDecision{
		{EventID: "EVT-001", Selected: true, RuleIDs: []string{"rule-1"}},
		{EventID: "EVT-002", Selected: true, RuleIDs: []string{"rule-1"}},
	}
	result, err := Episodes(context.Background(), events, decisions, Options{MaxGap: 30 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 episodes due to gap, got %d", len(result))
	}
}

func TestEpisodesMergesWithinGap(t *testing.T) {
	t1 := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 24, 12, 10, 0, 0, time.UTC)
	events := []domain.EventRecord{
		{EventID: "EVT-001", HostID: "HOST-A", User: "alice", TimestampUTC: &t1},
		{EventID: "EVT-002", HostID: "HOST-A", User: "alice", TimestampUTC: &t2},
	}
	decisions := []domain.FilterDecision{
		{EventID: "EVT-001", Selected: true, RuleIDs: []string{"rule-1"}},
		{EventID: "EVT-002", Selected: true, RuleIDs: []string{"rule-1"}},
	}
	result, err := Episodes(context.Background(), events, decisions, Options{MaxGap: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 episode within gap, got %d", len(result))
	}
}

func TestEpisodesDefaultGap(t *testing.T) {
	t1 := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 24, 12, 10, 0, 0, time.UTC)
	events := []domain.EventRecord{
		{EventID: "EVT-001", HostID: "HOST-A", User: "alice", TimestampUTC: &t1},
		{EventID: "EVT-002", HostID: "HOST-A", User: "alice", TimestampUTC: &t2},
	}
	decisions := []domain.FilterDecision{
		{EventID: "EVT-001", Selected: true, RuleIDs: []string{"rule-1"}},
		{EventID: "EVT-002", Selected: true, RuleIDs: []string{"rule-1"}},
	}
	result, err := Episodes(context.Background(), events, decisions, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 episode with 15-min default gap, got %d", len(result))
	}
}

func TestEpisodesSingleEventScore(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	events := []domain.EventRecord{
		{EventID: "EVT-001", HostID: "HOST-A", TimestampUTC: &now},
	}
	decisions := []domain.FilterDecision{
		{EventID: "EVT-001", Selected: true, RuleIDs: []string{"rule-1"}},
	}
	result, _ := Episodes(context.Background(), events, decisions, Options{})
	if len(result) != 1 || result[0].DeterministicScore != 0.5 {
		t.Fatalf("expected score 0.5 for single event, got %f", result[0].DeterministicScore)
	}
}

func TestEpisodesMultiEventScore(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	events := []domain.EventRecord{
		{EventID: "EVT-001", HostID: "HOST-A", TimestampUTC: &now},
		{EventID: "EVT-002", HostID: "HOST-A", TimestampUTC: &now},
	}
	decisions := []domain.FilterDecision{
		{EventID: "EVT-001", Selected: true, RuleIDs: []string{"rule-1"}},
		{EventID: "EVT-002", Selected: true, RuleIDs: []string{"rule-1"}},
	}
	result, _ := Episodes(context.Background(), events, decisions, Options{})
	if result[0].DeterministicScore != 0.7 {
		t.Fatalf("expected score 0.7 for multi-event, got %f", result[0].DeterministicScore)
	}
}

func TestEpisodesRespectsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Episodes(ctx, nil, nil, Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestEpisodesNilEvents(t *testing.T) {
	result, err := Episodes(context.Background(), nil, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 0 {
		t.Fatalf("expected 0, got %d", len(result))
	}
}

func TestNearFunction(t *testing.T) {
	t1 := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 24, 12, 5, 0, 0, time.UTC)
	t3 := time.Date(2026, 7, 24, 13, 0, 0, 0, time.UTC)
	e1 := domain.EventRecord{TimestampUTC: &t1}
	e2 := domain.EventRecord{TimestampUTC: &t2}
	e3 := domain.EventRecord{TimestampUTC: &t3}
	if !near(e1, e2, 10*time.Minute) {
		t.Fatal("should be near")
	}
	if near(e1, e3, 10*time.Minute) {
		t.Fatal("should not be near")
	}
	if near(e1, domain.EventRecord{}, 10*time.Minute) {
		t.Fatal("should not be near with nil second timestamp")
	}
}

func TestSortedFunction(t *testing.T) {
	m := map[string]struct{}{
		"zulu": {}, "alpha": {}, "beta": {},
	}
	result := sorted(m)
	if len(result) != 3 {
		t.Fatalf("expected 3, got %d", len(result))
	}
	if result[0] != "alpha" || result[1] != "beta" || result[2] != "zulu" {
		t.Fatalf("expected sorted, got %v", result)
	}
}

func TestSetsFunction(t *testing.T) {
	items := []marked{
		{e: domain.EventRecord{HostID: "HOST-A", User: "alice", EventID: "EVT-001"}, d: domain.FilterDecision{RuleIDs: []string{"r1"}}},
		{e: domain.EventRecord{HostID: "HOST-A", User: "alice", EventID: "EVT-002"}, d: domain.FilterDecision{RuleIDs: []string{"r2"}}},
	}
	host, user, rules, ids := sets(items)
	if len(host) != 1 || host[0] != "HOST-A" {
		t.Fatal("host set mismatch")
	}
	if len(user) != 1 || user[0] != "alice" {
		t.Fatal("user set mismatch")
	}
	if len(rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(rules))
	}
	if len(ids) != 2 {
		t.Fatalf("expected 2 IDs, got %d", len(ids))
	}
}

func TestEpisodeIDDeterminism(t *testing.T) {
	a := episodeID("key", []string{"id1", "id2"})
	b := episodeID("key", []string{"id1", "id2"})
	if a != b {
		t.Fatal("episode ID must be deterministic")
	}
}
