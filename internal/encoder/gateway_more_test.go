package encoder

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestValidateResponseErrors(t *testing.T) {
	events := []CanonicalEvent{{EventID: "e"}}
	base := Config{ModelID: "model", ModelSHA256: "hash"}
	for _, records := range [][]domain.EnrichmentRecord{
		nil,
		{{EventID: "other", ModelID: "model", ModelSHA256: "hash", InputSHA256: sum([]byte(`{"event_id":"e","host_id":"","artifact_type":"","event_type":"","description":""}`))}},
		{{EventID: "e", ModelID: "other", ModelSHA256: "hash"}},
		{{EventID: "e", ModelID: "model", ModelSHA256: "hash", InputSHA256: "other"}},
	} {
		if validateResponse(events, records, base) == nil {
			t.Fatal("expected validation error")
		}
	}
}

func TestCanonicalizeAndCircuitState(t *testing.T) {
	when := time.Date(2025, 1, 1, 1, 2, 3, 4, time.FixedZone("x", 3600))
	got := canonicalize(domain.EventRecord{EventID: "e", TimestampUTC: &when, Tags: []string{"z", "a"}})
	if got.TimestampUTC != "2025-01-01T00:02:03.000000004Z" || got.Tags[0] != "a" {
		t.Fatalf("canonical=%+v", got)
	}
	g := &Gateway{config: Config{BreakerFailures: 1, BreakerCooldown: time.Hour}}
	g.recordFailure()
	if g.allowAttempt() {
		t.Fatal("breaker should be open")
	}
	g.recordSuccess()
	if !g.allowAttempt() {
		t.Fatal("breaker should be closed")
	}
}

func TestEnrichCancelledAndFallbackError(t *testing.T) {
	g, err := New(Config{BatchSize: 1, MaxRetries: 0, BreakerFailures: 1, BreakerCooldown: time.Second, Fallback: func(context.Context, []CanonicalEvent) ([]domain.EnrichmentRecord, error) {
		return nil, context.Canceled
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Enrich(context.Background(), []domain.EventRecord{{EventID: "e"}}); err == nil {
		t.Fatal("expected fallback error")
	}
	if result, err := g.Enrich(context.Background(), nil); err != nil || len(result.Receipts) != 0 {
		t.Fatalf("empty=%+v %v", result, err)
	}
}

func TestEnrichRejectsAdapterResponses(t *testing.T) {
	for _, mode := range []string{"none", "malformed", "bad-id", "bad-model", "bad-hash"} {
		t.Run(mode, func(t *testing.T) {
			g, err := New(Config{Runner: encoderRunner(t, mode), ModelID: "model", ModelSHA256: strings.Repeat("a", 64), BatchSize: 1, MaxRetries: 0, BreakerFailures: 1, BreakerCooldown: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			result, err := g.Enrich(context.Background(), []domain.EventRecord{{EventID: "e"}})
			if err != nil || result.Receipts[0].Status != "fallback" {
				t.Fatalf("result=%+v err=%v", result, err)
			}
		})
	}
}

func TestEnrichStopsRetriesWhenContextIsCancelled(t *testing.T) {
	g, err := New(Config{Runner: encoderRunner(t, "fail"), ModelID: "model", ModelSHA256: strings.Repeat("a", 64), BatchSize: 1, MaxRetries: 1, BreakerFailures: 1, BreakerCooldown: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.Enrich(ctx, []domain.EventRecord{{EventID: "e"}}); err != context.Canceled {
		t.Fatalf("Enrich error = %v, want context.Canceled", err)
	}
}
