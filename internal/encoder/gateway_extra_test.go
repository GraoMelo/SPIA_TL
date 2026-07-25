package encoder

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/adapter"
	"github.com/armorking/sepia/internal/domain"
)

func TestNew_BatchSizeMustBePositive(t *testing.T) {
	_, err := New(Config{BatchSize: 0})
	if err == nil || err.Error() != "encoder batch size must be positive" {
		t.Fatalf("expected batch size error, got %v", err)
	}
}

func TestNew_InvalidRetryOrBreaker(t *testing.T) {
	msg := "invalid encoder retry or circuit breaker configuration"
	tests := []struct {
		name   string
		config Config
	}{
		{"MaxRetries negative", Config{BatchSize: 1, MaxRetries: -1}},
		{"BreakerFailures zero", Config{BatchSize: 1, MaxRetries: 0, BreakerFailures: 0}},
		{"BreakerCooldown zero", Config{BatchSize: 1, MaxRetries: 0, BreakerFailures: 1, BreakerCooldown: 0}},
		{"BreakerCooldown negative", Config{BatchSize: 1, MaxRetries: 0, BreakerFailures: 1, BreakerCooldown: -time.Second}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(tt.config)
			if err == nil || err.Error() != msg {
				t.Fatalf("expected %q, got %v", msg, err)
			}
		})
	}
}

func TestNew_RunnerWithoutModel(t *testing.T) {
	runner := new(adapter.Runner)
	msg := "enabled encoder requires model ID and SHA-256"
	tests := []struct {
		name   string
		config Config
	}{
		{"empty ModelID", Config{
			BatchSize: 1, MaxRetries: 0, BreakerFailures: 1, BreakerCooldown: time.Second,
			Runner: runner, ModelID: "", ModelSHA256: strings.Repeat("a", 64),
		}},
		{"wrong SHA256 length", Config{
			BatchSize: 1, MaxRetries: 0, BreakerFailures: 1, BreakerCooldown: time.Second,
			Runner: runner, ModelID: "model", ModelSHA256: "too-short",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(tt.config)
			if err == nil || err.Error() != msg {
				t.Fatalf("expected %q, got %v", msg, err)
			}
		})
	}
}

func TestNew_RunnerNilSuccess(t *testing.T) {
	g, err := New(Config{
		BatchSize: 1, MaxRetries: 0, BreakerFailures: 1, BreakerCooldown: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if g == nil {
		t.Fatal("expected non-nil gateway")
	}
}

func TestFallbackCustomFunction(t *testing.T) {
	runner := encoderRunner(t, "fail")
	called := false
	gateway, err := New(Config{
		Runner:          runner,
		ModelID:         "model",
		ModelSHA256:     strings.Repeat("a", 64),
		BatchSize:       1,
		MaxRetries:      0,
		BreakerFailures: 1,
		BreakerCooldown: time.Minute,
		Fallback: func(_ context.Context, events []CanonicalEvent) ([]domain.EnrichmentRecord, error) {
			called = true
			result := make([]domain.EnrichmentRecord, len(events))
			for i, e := range events {
				result[i] = domain.EnrichmentRecord{EventID: e.EventID, ModelID: "custom-fallback", Status: "custom"}
			}
			return result, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := gateway.Enrich(context.Background(), []domain.EventRecord{{EventID: "e1", Description: "test"}})
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("custom fallback was not called")
	}
	if len(result.Enrichments) != 1 || result.Enrichments[0].Status != "custom" || result.Enrichments[0].ModelID != "custom-fallback" {
		t.Fatalf("unexpected enrichments: %+v", result.Enrichments)
	}
	if len(result.Receipts) != 1 || result.Receipts[0].Status != "fallback" {
		t.Fatalf("unexpected receipts: %+v", result.Receipts)
	}
}

func TestEnrichBatchRunnerDisabled(t *testing.T) {
	gateway, err := New(Config{
		BatchSize:       1,
		MaxRetries:      0,
		BreakerFailures: 1,
		BreakerCooldown: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := gateway.Enrich(context.Background(), []domain.EventRecord{{EventID: "e1", Description: "test"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Enrichments) != 1 {
		t.Fatalf("expected 1 enrichment, got %d", len(result.Enrichments))
	}
	if result.Enrichments[0].Status != "unavailable" {
		t.Fatalf("expected status unavailable, got %s", result.Enrichments[0].Status)
	}
	if len(result.Receipts) != 1 || result.Receipts[0].Status != "fallback" {
		t.Fatalf("expected fallback receipt, got %+v", result.Receipts)
	}
	if len(result.Receipts[0].Warnings) == 0 || !strings.Contains(result.Receipts[0].Warnings[0], "encoder subprocess disabled") {
		t.Fatalf("expected warning about disabled subprocess, got warnings: %v", result.Receipts[0].Warnings)
	}
}
