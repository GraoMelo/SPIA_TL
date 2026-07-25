package parser

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestJournaldExternalCorpus(t *testing.T) {
	path := os.Getenv("SEPIA_JOURNAL_OBJECT")
	if path == "" {
		t.Skip("SEPIA_JOURNAL_OBJECT is not configured")
	}
	file, err := os.Open(path)
	var coverage *CoverageError
	if err != nil && !errors.As(err, &coverage) {
		t.Fatal(err)
	}
	defer file.Close()
	count := 0
	err = (Journald{}).Parse(context.Background(), file, "journal-e2e", func(event RawEvent) error {
		if event.Timestamp == nil || event.Description == "" || event.Offset <= 0 {
			t.Fatalf("invalid event: %#v", event)
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("expected at least one journal event")
	}
	t.Logf("decoded %d journal events", count)
}
