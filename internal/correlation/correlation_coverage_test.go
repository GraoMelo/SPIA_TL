package correlation

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestEpisodesSortsUnknownTimestamps(t *testing.T) {
	now := time.Now()
	events := []domain.EventRecord{{EventID: "unknown", HostID: "h"}, {EventID: "known", HostID: "h", TimestampUTC: &now}, {EventID: "unknown-two", HostID: "h"}}
	decisions := []domain.FilterDecision{{EventID: "unknown", Selected: true}, {EventID: "known", Selected: true}, {EventID: "unknown-two", Selected: true}}
	if _, err := Episodes(context.Background(), events, decisions, Options{}); err != nil {
		t.Fatal(err)
	}
}
