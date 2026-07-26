package normalize

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/parser"
)

func TestEventWithTimestampSetsClockConfidence(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	raw := parser.RawEvent{Timestamp: &now, VerificationState: "verified", Extensions: map[string]string{"k": "v"}}
	e, err := Event(context.Background(), Context{OperationID: "op", BundleID: "bnd", HostID: "hst"}, raw)
	if err != nil {
		t.Fatal(err)
	}
	if e.NormalizationState != "timestamp_utc_known" {
		t.Fatalf("expected timestamp_utc_known, got %s", e.NormalizationState)
	}
	if e.ClockConfidence != 1 {
		t.Fatalf("expected ClockConfidence 1, got %f", e.ClockConfidence)
	}
	if e.VerificationState != "verified" {
		t.Fatalf("expected verified, got %s", e.VerificationState)
	}
	if e.Extensions["k"] != "v" {
		t.Fatal("extensions not cloned")
	}
}

func TestEventWithNilVerificationDefaults(t *testing.T) {
	raw := parser.RawEvent{}
	e, err := Event(context.Background(), Context{}, raw)
	if err != nil {
		t.Fatal(err)
	}
	if e.VerificationState != "unverified" {
		t.Fatalf("expected unverified, got %s", e.VerificationState)
	}
}

func TestEventRespectsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Event(ctx, Context{}, parser.RawEvent{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestCloneNonNilMap(t *testing.T) {
	in := map[string]string{"a": "1", "b": "2"}
	out := clone(in)
	if len(out) != 2 || out["a"] != "1" || out["b"] != "2" {
		t.Fatal("clone mismatch")
	}
	out["a"] = "changed"
	if in["a"] != "1" {
		t.Fatal("clone should not alias original")
	}
}

func TestStreamClosedChannel(t *testing.T) {
	ch := make(chan parser.RawEvent)
	close(ch)
	err := Stream(context.Background(), Context{}, ch, func(e domain.EventRecord) error {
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
	ch := make(chan parser.RawEvent)
	err := Stream(ctx, Context{}, ch, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestStreamPropagatesEmitError(t *testing.T) {
	now := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	ch := make(chan parser.RawEvent, 1)
	ch <- parser.RawEvent{Timestamp: &now}
	close(ch)
	sentinel := errors.New("emit error")
	err := Stream(context.Background(), Context{HostID: "h"}, ch, func(e domain.EventRecord) error {
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
}
