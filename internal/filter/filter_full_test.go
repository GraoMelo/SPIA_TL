package filter

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestMatchFromFilter(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	e := domain.EventRecord{TimestampUTC: &now}
	if Match(e, Query{From: &now}) != true {
		t.Fatal("From: event at exact time should match")
	}
	before := now.Add(-time.Hour)
	if Match(e, Query{From: &before}) != true {
		t.Fatal("From: event after start should match")
	}
	after := now.Add(time.Hour)
	if Match(e, Query{From: &after}) != false {
		t.Fatal("From: event before start should not match")
	}
	if Match(domain.EventRecord{}, Query{From: &now}) != false {
		t.Fatal("From: nil timestamp should not match")
	}
}

func TestMatchToFilter(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	e := domain.EventRecord{TimestampUTC: &now}
	if Match(e, Query{To: &now}) != true {
		t.Fatal("To: event at exact time should match")
	}
	after := now.Add(time.Hour)
	if Match(e, Query{To: &after}) != true {
		t.Fatal("To: event before end should match")
	}
	before := now.Add(-time.Hour)
	if Match(e, Query{To: &before}) != false {
		t.Fatal("To: event after end should not match")
	}
	if Match(domain.EventRecord{}, Query{To: &now}) != false {
		t.Fatal("To: nil timestamp should not match")
	}
}

func TestStreamClosedChannel(t *testing.T) {
	ch := make(chan domain.EventRecord)
	close(ch)
	err := Stream(context.Background(), ch, Query{}, func(e domain.EventRecord) error {
		t.Fatal("should not be called")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStreamCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ch := make(chan domain.EventRecord)
	err := Stream(ctx, ch, Query{}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestStreamEmitsMatchingEvent(t *testing.T) {
	ch := make(chan domain.EventRecord, 1)
	ch <- domain.EventRecord{HostID: "h", User: "root"}
	close(ch)
	var got int
	err := Stream(context.Background(), ch, Query{User: "root"}, func(e domain.EventRecord) error {
		got++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("expected 1 emit, got %d", got)
	}
}

func TestStreamSkipsNonMatchingEvent(t *testing.T) {
	ch := make(chan domain.EventRecord, 1)
	ch <- domain.EventRecord{HostID: "h", User: "alice"}
	close(ch)
	var got int
	err := Stream(context.Background(), ch, Query{User: "root"}, func(e domain.EventRecord) error {
		got++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != 0 {
		t.Fatalf("expected 0 emits, got %d", got)
	}
}

func TestStreamPropagatesEmitError(t *testing.T) {
	ch := make(chan domain.EventRecord, 1)
	ch <- domain.EventRecord{HostID: "h", User: "root"}
	close(ch)
	sentinel := errors.New("emit err")
	err := Stream(context.Background(), ch, Query{User: "root"}, func(e domain.EventRecord) error {
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel, got %v", err)
	}
}
