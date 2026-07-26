package timeline

import (
	"context"
	"errors"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestMergeEmitError(t *testing.T) {
	stream := make(chan domain.EventRecord, 1)
	stream <- domain.EventRecord{EventID: "one"}
	close(stream)
	boom := errors.New("boom")
	if err := Merge(context.Background(), []<-chan domain.EventRecord{stream}, func(domain.EventRecord) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("Merge error = %v", err)
	}
}

func TestMergeStopsWhenCancelledAfterEmit(t *testing.T) {
	stream := make(chan domain.EventRecord, 1)
	stream <- domain.EventRecord{EventID: "one"}
	ctx, cancel := context.WithCancel(context.Background())
	if err := Merge(ctx, []<-chan domain.EventRecord{stream}, func(domain.EventRecord) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("Merge error = %v", err)
	}
}

func TestMergeRefillsStream(t *testing.T) {
	stream := make(chan domain.EventRecord, 2)
	stream <- domain.EventRecord{EventID: "one"}
	stream <- domain.EventRecord{EventID: "two"}
	close(stream)
	var got []domain.EventRecord
	if err := Merge(context.Background(), []<-chan domain.EventRecord{stream}, func(event domain.EventRecord) error {
		got = append(got, event)
		return nil
	}); err != nil || len(got) != 2 {
		t.Fatalf("Merge = %v, %v", got, err)
	}
}
