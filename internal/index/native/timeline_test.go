package native

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

func TestTimelinePutAndQuery(t *testing.T) {
	s := testStore(t, 4, Options{})
	ctx := context.Background()
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	evs := []evidence.Event{
		{
			EventID: "e1", DocID: "d1", ChunkID: "c1",
			DateStart: t0, Precision: "second", TZSource: "assumed_utc",
			EventType: "auth_failure", Summary: "fail", Evidence: "login failed",
			Confidence: 0.9,
			Entities:   []evidence.Entity{{Type: "user", Value: "alice", Norm: "alice"}},
			Provenance: []evidence.Provenance{{Kind: "rule", RuleID: "r1", ChunkID: "c1"}},
		},
		{
			EventID: "e2", DocID: "d2", ChunkID: "c2",
			DateStart: t1, DateEnd: &t1, Precision: "second", TZSource: "explicit",
			EventType: "file_delete", Summary: "del", Evidence: "deleted",
			Confidence: 0.4,
			Entities:   []evidence.Entity{{Type: "host", Value: "box1"}},
		},
	}
	if err := s.PutEvents(ctx, evs); err != nil {
		t.Fatal(err)
	}
	got, err := s.QueryEvents(ctx, TimelineQuery{MinConf: 0.8, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].EventID != "e1" {
		t.Fatalf("%+v", got)
	}
	from := t1.Add(-time.Minute)
	got, err = s.QueryEvents(ctx, TimelineQuery{From: &from, Types: []string{"file_delete"}, Order: "desc"})
	if err != nil || len(got) != 1 || got[0].EventID != "e2" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	got, err = s.QueryEvents(ctx, TimelineQuery{Entities: []string{"alice"}, DocIDs: []string{"d1"}})
	if err != nil || len(got) != 1 {
		t.Fatalf("entity %+v %v", got, err)
	}
	to := t1.Add(time.Second)
	got, err = s.QueryEvents(ctx, TimelineQuery{To: &to, Order: "asc", Offset: 0})
	if err != nil || len(got) != 2 {
		t.Fatalf("range %+v %v", got, err)
	}
	if got[1].DateEnd == nil {
		t.Fatal("expected date end")
	}
	if err := s.PutEvents(ctx, evs); err != nil {
		t.Fatal(err)
	}
}

func TestPutEventsSQLError(t *testing.T) {
	s := testStore(t, 4, Options{})
	if _, err := s.db.Exec(`DROP TABLE timeline_events`); err != nil {
		t.Fatal(err)
	}
	ev := evidence.Event{EventID: "x", DateStart: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := s.PutEvents(context.Background(), []evidence.Event{ev}); err == nil {
		t.Fatal("expected error")
	}
}

func TestTimelineNotOpen(t *testing.T) {
	s := New(Options{})
	if err := s.PutEvents(context.Background(), nil); err == nil {
		t.Fatal("expected error")
	}
	if _, err := s.QueryEvents(context.Background(), TimelineQuery{}); err == nil {
		t.Fatal("expected error")
	}
}
