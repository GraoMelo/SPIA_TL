package timeline

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

func buildSynthetic(n int) *Timeline {
	tl := New(nil)
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	evs := make([]evidence.Event, n)
	prov := []evidence.Provenance{{Kind: "rule", RuleID: "bench", ChunkID: "c"}}
	for i := 0; i < n; i++ {
		evs[i] = evidence.Event{
			EventID:    fmt.Sprintf("%08d", i),
			DocID:      "d",
			DateStart:  base.Add(time.Duration(i) * time.Second),
			TZSource:   "assumed_utc",
			EventType:  "document_reference",
			Confidence: 1,
			Provenance: prov,
		}
	}
	tl.Add(evs...)
	return tl
}

func BenchmarkQuery30Day(b *testing.B) {
	tl := buildSynthetic(5_000_000)
	from := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(30 * 24 * time.Hour)
	q := TimelineQuery{From: &from, To: &to, Limit: 1000}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := tl.Query(context.Background(), q); err != nil {
			b.Fatal(err)
		}
	}
}
