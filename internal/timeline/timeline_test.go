package timeline

import (
	"context"
	"github.com/armorking/sepia/internal/domain"
	"testing"
	"time"
)

func TestSortAndMerge(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Minute)
	events := []domain.EventRecord{{EventID: "unknown"}, {EventID: "b", TimestampUTC: &t1}, {EventID: "a", TimestampUTC: &t0}}
	Sort(events)
	if events[0].EventID != "a" || events[2].EventID != "unknown" {
		t.Fatalf("order: %#v", events)
	}
	a, b := make(chan domain.EventRecord, 1), make(chan domain.EventRecord, 1)
	a <- events[0]
	b <- events[1]
	close(a)
	close(b)
	var ids []string
	if err := Merge(context.Background(), []<-chan domain.EventRecord{a, b}, func(e domain.EventRecord) error { ids = append(ids, e.EventID); return nil }); err != nil {
		t.Fatal(err)
	}
	if ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("merge: %v", ids)
	}
}
