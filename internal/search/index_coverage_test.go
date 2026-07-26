package search

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestAddCancelledAndSaveInvalidPath(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := New().Add(ctx, domain.EventRecord{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Add error = %v", err)
	}
	if err := New().Save(context.Background(), filepath.Join(t.TempDir(), "missing", "index")); err == nil {
		t.Fatal("expected create error")
	}
}

func TestQueryDisjointTerms(t *testing.T) {
	x := New()
	if err := x.Add(context.Background(), domain.EventRecord{EventID: "one", Description: "alpha common"}); err != nil {
		t.Fatal(err)
	}
	if got, err := x.Query(context.Background(), "alpha absent", 0); err != nil || len(got) != 0 {
		t.Fatalf("Query = %v, %v", got, err)
	}
	if err := x.Add(context.Background(), domain.EventRecord{EventID: "two", Description: "beta common"}); err != nil {
		t.Fatal(err)
	}
	if got, err := x.Query(context.Background(), "alpha beta", 0); err != nil || len(got) != 0 {
		t.Fatalf("Query intersection = %v, %v", got, err)
	}
}

func TestLoadRejectsOversizedRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.jsonl")
	if err := os.WriteFile(path, make([]byte, 16*1024*1024+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(context.Background(), path); err == nil {
		t.Fatal("expected scanner error")
	}
}
