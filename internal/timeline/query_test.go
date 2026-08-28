package timeline

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

type panicEmbedder struct{}

func (panicEmbedder) ModelID() string     { panic("embedder") }
func (panicEmbedder) ModelSHA256() string { panic("embedder") }
func (panicEmbedder) Dim() int            { panic("embedder") }
func (panicEmbedder) MaxBatch() int       { panic("embedder") }
func (panicEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	panic("embedder")
}

func sampleEvent(id, typ, kind, doc string, ts time.Time, ents ...evidence.Entity) evidence.Event {
	return evidence.Event{
		EventID:    id,
		DocID:      doc,
		ChunkID:    "c",
		DateStart:  ts,
		Precision:  "second",
		TZSource:   "assumed_utc",
		EventType:  typ,
		Entities:   ents,
		Confidence: 1,
		Provenance: []evidence.Provenance{{Kind: kind, RuleID: "r", ChunkID: "c"}},
	}
}

func TestQueryNeverCallsModel(t *testing.T) {
	tl := New(evidence.FixedClock{T: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	tl.Embedder = panicEmbedder{}
	ts := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	tl.Add(sampleEvent("a", "auth_failure", "rule", "d1", ts))
	from := ts.Add(-time.Hour)
	to := ts.Add(time.Hour)
	if _, err := tl.Query(context.Background(), TimelineQuery{From: &from, To: &to}); err != nil {
		t.Fatal(err)
	}
	if _, err := tl.Buckets(context.Background(), TimelineQuery{From: &from, To: &to}, "hour"); err != nil {
		t.Fatal(err)
	}
}

func TestRulesOnlyExcludesModelEvents(t *testing.T) {
	tl := New(nil)
	ts := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	tl.Add(
		sampleEvent("rule-1", "auth_failure", "rule", "d", ts),
		sampleEvent("model-1", "encryption", "model", "d", ts.Add(time.Second)),
	)
	all, err := tl.Query(context.Background(), TimelineQuery{})
	if err != nil || len(all) != 2 {
		t.Fatalf("all=%d err=%v", len(all), err)
	}
	rules, err := tl.Query(context.Background(), TimelineQuery{RulesOnly: true})
	if err != nil || len(rules) != 1 || rules[0].EventID != "rule-1" {
		t.Fatalf("rules=%v err=%v", rules, err)
	}
}

func TestBucketsBoundaryInclusive(t *testing.T) {
	tl := New(nil)
	from := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
	tl.Add(
		sampleEvent("start", "auth_failure", "rule", "d", from),
		sampleEvent("end", "auth_failure", "rule", "d", to),
	)
	got, err := tl.Query(context.Background(), TimelineQuery{From: &from, To: &to})
	if err != nil || len(got) != 2 {
		t.Fatalf("query n=%d err=%v", len(got), err)
	}
	buckets, err := tl.Buckets(context.Background(), TimelineQuery{From: &from, To: &to}, "day")
	if err != nil {
		t.Fatal(err)
	}
	var n int
	for _, b := range buckets {
		n += b.Count
	}
	if n != 2 {
		t.Fatalf("bucket count %d buckets=%v", n, buckets)
	}
}

func TestQueryOrderStable(t *testing.T) {
	tl := New(nil)
	ts := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	tl.Add(
		sampleEvent("b", "auth_failure", "rule", "d", ts),
		sampleEvent("a", "auth_failure", "rule", "d", ts),
		sampleEvent("c", "auth_failure", "rule", "d", ts.Add(time.Second)),
	)
	got, err := tl.Query(context.Background(), TimelineQuery{})
	if err != nil || len(got) != 3 {
		t.Fatalf("n=%d err=%v", len(got), err)
	}
	if got[0].EventID != "a" || got[1].EventID != "b" || got[2].EventID != "c" {
		t.Fatalf("order %s %s %s", got[0].EventID, got[1].EventID, got[2].EventID)
	}
	limited, err := tl.Query(context.Background(), TimelineQuery{Order: "desc", Limit: 1})
	if err != nil || len(limited) != 1 || limited[0].EventID != "c" {
		t.Fatalf("desc limit %+v err=%v", limited, err)
	}
	desc, err := tl.Query(context.Background(), TimelineQuery{Order: "desc"})
	if err != nil || desc[0].EventID != "c" || desc[1].EventID != "a" || desc[2].EventID != "b" {
		ids := []string{}
		for _, e := range desc {
			ids = append(ids, e.EventID)
		}
		t.Fatalf("desc %v", ids)
	}
}

func TestQueryFiltersAndPaging(t *testing.T) {
	tl := New(nil)
	ts := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	tl.Add(
		sampleEvent("1", "auth_failure", "rule", "d1", ts, evidence.Entity{Norm: "host-a"}),
		sampleEvent("2", "file_delete", "rule", "d2", ts.Add(time.Minute), evidence.Entity{Value: "host-b"}),
		func() evidence.Event {
			e := sampleEvent("3", "auth_failure", "rule", "d1", ts.Add(2*time.Minute))
			e.Confidence = 0.2
			e.TZSource = ""
			return e
		}(),
	)
	from := ts
	to := ts.Add(3 * time.Minute)
	got, err := tl.Query(context.Background(), TimelineQuery{From: &from, To: &to, Types: []string{"auth_failure"}, DocIDs: []string{"d1"}, MinConf: 0.5})
	if err != nil || len(got) != 1 || got[0].EventID != "1" {
		t.Fatalf("filter %+v err=%v", got, err)
	}
	ent, err := tl.Query(context.Background(), TimelineQuery{Entities: []string{"HOST-B"}})
	if err != nil || len(ent) != 1 || ent[0].EventID != "2" {
		t.Fatalf("entity %+v", ent)
	}
	page, err := tl.Query(context.Background(), TimelineQuery{Offset: 1, Limit: 1})
	if err != nil || len(page) != 1 {
		t.Fatalf("page %+v", page)
	}
	empty, err := tl.Query(context.Background(), TimelineQuery{Offset: 99})
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty page %+v", empty)
	}
	if _, err := tl.Query(context.Background(), TimelineQuery{Types: []string{"nope"}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tl.Query(ctx, TimelineQuery{}); err == nil {
		t.Fatal("expected cancel")
	}
	if _, err := tl.Buckets(ctx, TimelineQuery{}, "day"); err == nil {
		t.Fatal("expected cancel buckets")
	}
	hour, err := tl.Buckets(context.Background(), TimelineQuery{}, "hour")
	if err != nil || len(hour) == 0 {
		t.Fatalf("hour %v", hour)
	}
	week, err := tl.Buckets(context.Background(), TimelineQuery{}, "week")
	if err != nil || len(week) == 0 {
		t.Fatalf("week %v", week)
	}
}

func TestQueryEdgeBranches(t *testing.T) {
	tl := &Timeline{}
	ts := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	tl.Add(sampleEvent("z", "auth_failure", "rule", "d", ts))
	from := ts.Add(time.Hour)
	to := ts
	got, err := tl.Query(context.Background(), TimelineQuery{From: &from, To: &to})
	if err != nil || len(got) != 0 {
		t.Fatalf("inverted range %+v err=%v", got, err)
	}
	page := pageEvents([]evidence.Event{sampleEvent("z", "auth_failure", "rule", "d", ts)}, -1, 0)
	if len(page) != 1 {
		t.Fatalf("neg offset %d", len(page))
	}
	if queryMatchesRulesOnly(evidence.Event{}, true) {
		t.Fatal("empty provenance")
	}
	b, err := tl.Buckets(context.Background(), TimelineQuery{}, "")
	if err != nil || len(b) != 1 || b[0].Unit != "day" {
		t.Fatalf("default unit %+v", b)
	}
	tl.freeze()
	tl.freeze()
}

func TestAddSkipsInvalid(t *testing.T) {
	tl := New(nil)
	tl.Add(evidence.Event{EventID: ""}, evidence.Event{EventID: "x", TZSource: "explicit"})
	got, _ := tl.Query(context.Background(), TimelineQuery{})
	if len(got) != 0 {
		t.Fatalf("skipped provenance: %v", got)
	}
}

func TestBucketFillRange(t *testing.T) {
	tl := New(nil)
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)
	tl.Add(sampleEvent("only", "auth_failure", "rule", "d", from))
	b, err := tl.Buckets(context.Background(), TimelineQuery{From: &from, To: &to}, "day")
	if err != nil || len(b) != 3 {
		t.Fatalf("fill n=%d err=%v", len(b), err)
	}
	if b[0].Count != 1 || b[1].Count != 0 || b[2].Count != 0 {
		t.Fatalf("%v", b)
	}
}
