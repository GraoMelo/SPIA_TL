package gapdetect

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

func TestLogClearedDetectsClear(t *testing.T) {
	ts := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	in := Input{
		ClearLogs: []LogClearEvent{
			{Path: "/var/log/auth.log", When: ts, Witness: "evtx-1102", ChunkID: "c1", SourceKind: "evtx"},
			{Path: "/var/log/auth.log", When: ts, Witness: "evtx-1102-dup", ChunkID: "c2", SourceKind: "evtx"},
			{Path: "/var/log/syslog", When: ts, Witness: "journalctl", ChunkID: "c3", SourceKind: "app"},
		},
	}
	gaps, err := (logCleared{}).Detect(context.Background(), prepareInput(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 2 {
		t.Fatalf("gaps=%d want 2 (dedup on path)", len(gaps))
	}
	bySub := map[string]evidence.Gap{}
	for _, g := range gaps {
		bySub[g.Subject] = g
	}
	a := bySub["/var/log/auth.log"]
	if a.Kind != KindLogCleared || !a.Absent || len(a.Witnesses) == 0 {
		t.Fatalf("%+v", a)
	}
	if len(a.Provenance) != 1 || a.Provenance[0].RuleID != "gap.log_cleared" {
		t.Fatalf("provenance %+v", a.Provenance)
	}
	if a.Confidence <= 0 {
		t.Fatalf("confidence %f", a.Confidence)
	}
}

func TestLogClearedSkipsEmptyAndNoisy(t *testing.T) {
	in := Input{
		ClearLogs: []LogClearEvent{
			{Path: "", When: time.Now()},
			{Path: "/tmp/app-2026.tmp", When: time.Now(), Witness: "w"},
		},
	}
	gaps, err := (logCleared{}).Detect(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 0 {
		t.Fatalf("gaps=%d want 0", len(gaps))
	}
}

func TestLogClearAssertionDefaults(t *testing.T) {
	a := logClearAssertion(LogClearEvent{Path: "/x", When: time.Now()})
	if a.Witness != "log-clear" || a.SourceKind != "evtx" {
		t.Fatalf("%+v", a)
	}
}

func TestLogClearedDetectCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	in := Input{ClearLogs: []LogClearEvent{{Path: "/x", When: time.Now(), Witness: "w"}}}
	if _, err := (logCleared{}).Detect(ctx, in); err == nil {
		t.Fatal("expected ctx error")
	}
}

func TestLogClearedIDAndRegistered(t *testing.T) {
	d := logCleared{}
	if d.ID() != KindLogCleared {
		t.Fatalf("id %s", d.ID())
	}
	found := false
	for _, det := range DefaultDetectors() {
		if det.ID() == KindLogCleared {
			found = true
		}
	}
	if !found {
		t.Fatal("log_cleared not registered in DefaultDetectors")
	}
}