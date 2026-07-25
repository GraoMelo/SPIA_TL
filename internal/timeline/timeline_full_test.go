package timeline

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestLessAllTieBreakers(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		a, b domain.EventRecord
		want bool
	}{
		{"a has nil timestamp, b doesn't", domain.EventRecord{TimestampUTC: nil}, domain.EventRecord{TimestampUTC: &now}, false},
		{"b has nil timestamp, a doesn't", domain.EventRecord{TimestampUTC: &now}, domain.EventRecord{TimestampUTC: nil}, true},
		{"both nil timestamp tie-break on HostID", domain.EventRecord{HostID: "a"}, domain.EventRecord{HostID: "b"}, true},
		{"both nil timestamp tie-break on HostID reverse", domain.EventRecord{HostID: "b"}, domain.EventRecord{HostID: "a"}, false},
		{"a before b", domain.EventRecord{TimestampUTC: &now}, domain.EventRecord{TimestampUTC: func() *time.Time { t := now.Add(time.Minute); return &t }()}, true},
		{"b before a", domain.EventRecord{TimestampUTC: &now}, domain.EventRecord{TimestampUTC: func() *time.Time { t := now.Add(-time.Minute); return &t }()}, false},
		{"same timestamp tie-break on EventID", domain.EventRecord{TimestampUTC: &now, EventID: "a"}, domain.EventRecord{TimestampUTC: &now, EventID: "b"}, true},
		{"same timestamp tie-break on EventID reverse", domain.EventRecord{TimestampUTC: &now, EventID: "b"}, domain.EventRecord{TimestampUTC: &now, EventID: "a"}, false},
		{"same timestamp, same EventID, tie-break on Offset",
			domain.EventRecord{TimestampUTC: &now, EventID: "x", RawReference: domain.RawReference{Offset: 1}},
			domain.EventRecord{TimestampUTC: &now, EventID: "x", RawReference: domain.RawReference{Offset: 2}},
			true,
		},
		{"same timestamp, same EventID, same Offset, tie-break on Line",
			domain.EventRecord{TimestampUTC: &now, EventID: "x", RawReference: domain.RawReference{Offset: 1, Line: 5}},
			domain.EventRecord{TimestampUTC: &now, EventID: "x", RawReference: domain.RawReference{Offset: 1, Line: 10}},
			true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Less(c.a, c.b)
			if got != c.want {
				t.Fatalf("Less(a,b) = %v, want %v", got, c.want)
			}
		})
	}
}

func TestMergeStreamClosedEmpty(t *testing.T) {
	ch := make(chan domain.EventRecord)
	close(ch)
	err := Merge(context.Background(), []<-chan domain.EventRecord{ch}, func(e domain.EventRecord) error {
		t.Fatal("should not be called")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMergeCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ch := make(chan domain.EventRecord)
	err := Merge(ctx, []<-chan domain.EventRecord{ch}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestMergeMidStreamCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ch := make(chan domain.EventRecord, 2)
	ch <- domain.EventRecord{EventID: "a", TimestampUTC: &t0}
	ch <- domain.EventRecord{EventID: "b", TimestampUTC: &t0}
	var emitted int
	err := Merge(ctx, []<-chan domain.EventRecord{ch, ch}, func(e domain.EventRecord) error {
		emitted++
		if emitted == 1 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v (emitted=%d)", err, emitted)
	}
}

func TestMergePropagatesEmitError(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ch := make(chan domain.EventRecord, 1)
	ch <- domain.EventRecord{EventID: "a", TimestampUTC: &t0}
	close(ch)
	sentinel := errors.New("emit err")
	err := Merge(context.Background(), []<-chan domain.EventRecord{ch}, func(e domain.EventRecord) error {
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel, got %v", err)
	}
}
