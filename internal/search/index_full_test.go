package search

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestAddReplaceExistingID(t *testing.T) {
	ctx := context.Background()
	x := New()
	x.Add(ctx, domain.EventRecord{EventID: "E-001", Description: "curl payload"})
	x.Add(ctx, domain.EventRecord{EventID: "E-001", Description: "wget download"})
	got, err := x.Query(ctx, "curl", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 results (curl removed), got %d", len(got))
	}
	got, err = x.Query(ctx, "wget", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 result for wget, got %d", len(got))
	}
}

func TestQueryEmptyText(t *testing.T) {
	ctx := context.Background()
	x := New()
	x.Add(ctx, domain.EventRecord{EventID: "E-001", Description: "test"})
	got, err := x.Query(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 results, got %d", len(got))
	}
}

func TestQueryCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	x := New()
	_, err := x.Query(ctx, "test", 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestQueryWithLimit(t *testing.T) {
	ctx := context.Background()
	x := New()
	for _, e := range []domain.EventRecord{
		{EventID: "E-001", Description: "curl payload"},
		{EventID: "E-002", Description: "curl cmdline"},
		{EventID: "E-003", Description: "curl script"},
	} {
		x.Add(ctx, e)
	}
	got, err := x.Query(ctx, "curl", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 results, got %d", len(got))
	}
}

func TestSaveCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	x := New()
	x.Add(ctx, domain.EventRecord{EventID: "E-001", Description: "test"})
	path := filepath.Join(t.TempDir(), "idx.jsonl")
	cancel()
	err := x.Save(ctx, path)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestLoadRejectsMalformedJSONL(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bad.jsonl")
	os.WriteFile(path, []byte("not json\n"), 0600)
	_, err := Load(ctx, path)
	if err == nil {
		t.Fatal("expected error for malformed JSONL")
	}
}

func TestLoadNonExistentFile(t *testing.T) {
	ctx := context.Background()
	_, err := Load(ctx, filepath.Join(t.TempDir(), "nonexistent.jsonl"))
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestLoadCancelledContext(t *testing.T) {
	ctx := context.Background()
	x := New()
	x.Add(ctx, domain.EventRecord{EventID: "E-001", Description: "test"})
	path := filepath.Join(t.TempDir(), "idx.jsonl")
	x.Save(ctx, path)
	emptyCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Load(emptyCtx, path)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
