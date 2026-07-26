package normalize

import (
	"context"
	"errors"
	"testing"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/parser"
)

func TestStreamEmitError(t *testing.T) {
	in := make(chan parser.RawEvent, 1)
	in <- parser.RawEvent{}
	close(in)
	boom := errors.New("boom")
	if err := Stream(context.Background(), Context{}, in, func(domain.EventRecord) error { return boom }); err == nil {
		t.Fatal("expected emit error")
	}
}

func TestStreamPassesEventCancellationThroughEvent(t *testing.T) {
	for range 100 {
		ctx, cancel := context.WithCancel(context.Background())
		in := make(chan parser.RawEvent, 1)
		in <- parser.RawEvent{}
		cancel()
		if err := Stream(ctx, Context{}, in, func(domain.EventRecord) error { return nil }); !errors.Is(err, context.Canceled) {
			t.Fatalf("Stream error = %v", err)
		}
	}
}
