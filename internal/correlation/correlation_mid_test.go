package correlation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestEpisodesCancelledWithEvents(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	events := []domain.EventRecord{
		{EventID: "EVT-001", HostID: "HOST-A", TimestampUTC: &now},
	}
	decisions := []domain.FilterDecision{
		{EventID: "EVT-001", Selected: true, RuleIDs: []string{"rule-1"}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Episodes(ctx, events, decisions, Options{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
