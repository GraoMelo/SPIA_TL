package rules

import (
	"context"
	"errors"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestEvaluateCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Evaluate(ctx, []domain.EventRecord{{Description: "curl /tmp/x"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestAppendUniqueDuplicate(t *testing.T) {
	in := []string{"a", "b"}
	got := appendUnique(in, "a")
	if len(got) != 2 {
		t.Fatalf("expected 2 elements, got %d", len(got))
	}
	got2 := appendUnique(in, "c")
	if len(got2) != 3 {
		t.Fatalf("expected 3 elements, got %d", len(got2))
	}
}

func TestEvaluateWithDupRuleID(t *testing.T) {
	events := []domain.EventRecord{
		{EventID: "x", TimestampUTC: nil, Description: "curl /tmp/x root remote login", EventType: "authentication", Action: "login", Outcome: "success", User: "root", SourceIP: "10.0.0.1"},
	}
	out, err := Evaluate(context.Background(), events)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 decision, got %d", len(out))
	}
}
