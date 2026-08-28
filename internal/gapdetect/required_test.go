package gapdetect

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

func testClock() evidence.Clock {
	return evidence.FixedClock{T: time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)}
}

func runAll(t *testing.T, in Input) Report {
	t.Helper()
	if in.Clock == nil {
		in.Clock = testClock()
	}
	r, err := Run(context.Background(), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func gapsOf(r Report, kind string) []evidence.Gap {
	var out []evidence.Gap
	for _, g := range r.Gaps {
		if g.Kind == kind {
			out = append(out, g)
		}
	}
	return out
}

func TestReferencedMissingBasic(t *testing.T) {
	when := time.Date(2026, 1, 1, 3, 14, 0, 0, time.UTC)
	in := Input{
		Assertions: NewAssertionIndex([]Assertion{{
			Subject:    "/docs/a.xlsx",
			Witness:    "invoice.docx",
			SourceKind: "document",
			ChunkID:    "c1",
			When:       when,
		}}, PathOptions{}),
		Events: SliceEvents{{
			DateStart: when,
			EventType: "file_delete",
			Evidence:  "/docs/a.xlsx",
			Summary:   "deleted",
			Entities:  []evidence.Entity{{Type: "path", Value: "/docs/a.xlsx", Norm: "/docs/a.xlsx"}},
		}},
	}
	r := runAll(t, in)
	gs := gapsOf(r, KindReferencedMissing)
	if len(gs) != 1 {
		t.Fatalf("got %d gaps", len(gs))
	}
	if gs[0].Subject != "/docs/a.xlsx" {
		t.Fatalf("subject %q", gs[0].Subject)
	}
	if !gs[0].Absent {
		t.Fatal("expected absent")
	}
	if gs[0].GapID != evidence.GapID(KindReferencedMissing, gs[0].Subject) {
		t.Fatalf("gap id %s", gs[0].GapID)
	}
	if gs[0].FirstSeen.IsZero() {
		t.Fatal("first_seen")
	}
}

func TestReferencedMissingSuppressedByAllowlist(t *testing.T) {
	in := Input{
		Assertions: NewAssertionIndex([]Assertion{{
			Subject:    "/windows/system32/ntdll.dll",
			Witness:    "doc",
			SourceKind: "document",
			ChunkID:    "c1",
		}}, PathOptions{}),
		Allowlist: Allowlist{Prefixes: []string{"/windows"}},
	}
	r := runAll(t, in)
	if len(gapsOf(r, KindReferencedMissing)) != 0 {
		t.Fatal("allowlist leaked")
	}
}

func TestReferencedMissingNotAGapWhenVolumeNotCollected(t *testing.T) {
	in := Input{
		Assertions: NewAssertionIndex([]Assertion{{
			Subject:    "/secret/a.xlsx",
			Witness:    "doc",
			SourceKind: "document",
			ChunkID:    "c1",
			Volume:     "D:",
		}}, PathOptions{}),
		Collected: NewCollectedIndex(nil, []string{"C:"}, nil),
	}
	r := runAll(t, in)
	if len(gapsOf(r, KindReferencedMissing)) != 0 {
		t.Fatal("uncollected volume leaked")
	}
}

func TestJournalOrphan(t *testing.T) {
	when := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	in := Input{
		Journal: []JournalEntry{{
			Path:    "/secret/payload.exe",
			Op:      "create",
			When:    when,
			Witness: "$UsnJrnl",
			ChunkID: "j1",
		}},
	}
	r := runAll(t, in)
	gs := gapsOf(r, KindJournalOrphan)
	if len(gs) != 1 {
		t.Fatalf("got %d", len(gs))
	}
	if gs[0].Subject != "/secret/payload.exe" {
		t.Fatalf("subject %q", gs[0].Subject)
	}
}

func TestSequenceGapEventRecordID(t *testing.T) {
	var pts []SequencePoint
	for _, id := range []int64{1, 2, 3, 7, 8} {
		pts = append(pts, SequencePoint{Stream: "Security.evtx", RecordID: id, Witness: "evtx", ChunkID: "e1"})
	}
	r := runAll(t, Input{Sequences: pts})
	gs := gapsOf(r, KindSequenceGap)
	if len(gs) != 1 {
		t.Fatalf("got %d %#v", len(gs), gs)
	}
	if gs[0].Subject != "Security.evtx|4-6" {
		t.Fatalf("subject %q", gs[0].Subject)
	}
}

func TestTemporalHoleThreshold(t *testing.T) {
	start := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	step := time.Minute
	var pts []CadencePoint
	for i := 0; i < 10; i++ {
		pts = append(pts, CadencePoint{Stream: "auth.log", At: start.Add(time.Duration(i) * step), Cadence: step, Witness: "syslog", ChunkID: "l1"})
	}
	holeStart := start.Add(9 * step)
	resume := holeStart.Add(6 * time.Hour)
	for i := 0; i < 10; i++ {
		pts = append(pts, CadencePoint{Stream: "auth.log", At: resume.Add(time.Duration(i) * step), Cadence: step, Witness: "syslog", ChunkID: "l1"})
	}
	short := start
	for i := 0; i < 5; i++ {
		pts = append(pts, CadencePoint{Stream: "kern.log", At: short.Add(time.Duration(i) * step), Cadence: step, Witness: "syslog", ChunkID: "l2"})
	}
	pts = append(pts, CadencePoint{Stream: "kern.log", At: short.Add(4*step + 5*time.Hour), Cadence: step, Witness: "syslog", ChunkID: "l2"})
	r := runAll(t, Input{Cadence: pts})
	gs := gapsOf(r, KindTemporalHole)
	if len(gs) != 1 {
		t.Fatalf("got %d %#v", len(gs), gs)
	}
}

func TestHashMismatchAgainstManifest(t *testing.T) {
	in := Input{
		Collected: NewCollectedIndex([]CollectedFile{{Path: "/bin/tool.exe", Hash: "bbbbbbbb"}}, nil, nil),
		Manifest:  []ManifestFile{{Path: "/bin/tool.exe", SHA256: "aaaaaaaa", Witness: "catfish", ChunkID: "m1"}},
	}
	r := runAll(t, in)
	gs := gapsOf(r, KindHashMismatch)
	if len(gs) != 1 {
		t.Fatalf("got %d", len(gs))
	}
	if gs[0].Absent {
		t.Fatal("present file is not absent")
	}
}

func TestMassRenameWindow(t *testing.T) {
	base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	fast := runAll(t, Input{Renames: makeRenames(base, 200, time.Millisecond, "C:", ".docx")})
	if len(gapsOf(fast, KindMassRename)) != 1 {
		t.Fatal("90s burst not detected")
	}
	slow := runAll(t, Input{Renames: makeRenames(base, 200, 30*24*time.Hour/200, "C:", ".docx")})
	if len(gapsOf(slow, KindMassRename)) != 0 {
		t.Fatal("30d spread should not detect")
	}
}

func TestEntropyShiftIgnoresAlreadyCompressed(t *testing.T) {
	in := Input{Entropy: []EntropySample{
		{Path: "/a.zip", DeclaredExt: ".zip", Entropy: 7.99, Witness: "w", ChunkID: "c"},
		{Path: "/b.jpg", DeclaredExt: "jpg", Entropy: 7.99, Witness: "w", ChunkID: "c"},
		{Path: "/c.bin", DeclaredExt: ".bin", Entropy: 7.99, AlreadyCompressed: true, Witness: "w", ChunkID: "c"},
	}}
	r := runAll(t, in)
	if len(gapsOf(r, KindEntropyShift)) != 0 {
		t.Fatal("compressed types fired")
	}
}

func TestRansomwareScoreWeights(t *testing.T) {
	cases := []struct {
		name  string
		s     SignalSet
		milli int
	}{
		{"none", SignalSet{}, 0},
		{"S1", SignalSet{S1: true}, 300},
		{"S2", SignalSet{S2: true}, 200},
		{"S3", SignalSet{S3: true}, 200},
		{"S4", SignalSet{S4: true}, 100},
		{"S5", SignalSet{S5: true}, 150},
		{"S6", SignalSet{S6: true}, 50},
		{"S3S4", SignalSet{S3: true, S4: true}, 300},
		{"S1S2S4", SignalSet{S1: true, S2: true, S4: true}, 600},
		{"S1S2S5", SignalSet{S1: true, S2: true, S5: true}, 650},
		{"S1S6", SignalSet{S1: true, S6: true}, 350},
		{"all", SignalSet{S1: true, S2: true, S3: true, S4: true, S5: true, S6: true}, 1000},
	}
	for _, tc := range cases {
		if got := CompositeMilli(tc.s); got != tc.milli {
			t.Fatalf("%s: milli %d want %d", tc.name, got, tc.milli)
		}
		want := float64(tc.milli) / 1000
		if got := CompositeScore(tc.s); got != want {
			t.Fatalf("%s: score %v want %v", tc.name, got, want)
		}
	}
}

func TestRansomwareNoFalsePositiveOnBackupVault(t *testing.T) {
	var ent []EntropySample
	var mag []MagicSample
	for i := 0; i < 8; i++ {
		p := "/vault/backup" + strconv.Itoa(i) + ".docx"
		ent = append(ent, EntropySample{Path: p, DeclaredExt: ".docx", Entropy: 7.95, Witness: "vault", ChunkID: "v1"})
		mag = append(mag, MagicSample{Path: p, Ext: ".docx", Magic: "XXXX", Witness: "vault", ChunkID: "v1"})
	}
	r := runAll(t, Input{Entropy: ent, Magic: mag})
	if len(gapsOf(r, KindRansomware)) != 0 {
		t.Fatal("static vault fired ransomware")
	}
}

func TestGapIDIdempotent(t *testing.T) {
	in := Input{
		Assertions: NewAssertionIndex([]Assertion{{
			Subject: "/docs/a.xlsx", Witness: "d", SourceKind: "document", ChunkID: "c",
		}}, PathOptions{}),
	}
	a := runAll(t, in)
	b := runAll(t, in)
	if len(a.Gaps) == 0 || len(a.Gaps) != len(b.Gaps) {
		t.Fatalf("len %d %d", len(a.Gaps), len(b.Gaps))
	}
	for i := range a.Gaps {
		if a.Gaps[i].GapID != b.Gaps[i].GapID {
			t.Fatalf("diverged %s %s", a.Gaps[i].GapID, b.Gaps[i].GapID)
		}
		if a.Gaps[i].GapID != evidence.GapID(a.Gaps[i].Kind, a.Gaps[i].Subject) {
			t.Fatal("not GapID formula")
		}
	}
}

func TestEveryGapHasProvenance(t *testing.T) {
	r := runAll(t, corpusGapInput())
	if len(r.Gaps) == 0 {
		t.Fatal("corpus produced no gaps")
	}
	for _, g := range r.Gaps {
		if len(g.Provenance) == 0 {
			t.Fatalf("no provenance %s %s", g.Kind, g.Subject)
		}
		ok := false
		for _, p := range g.Provenance {
			if p.Kind != "" && (p.RuleID != "" || (p.ModelID != "" && p.ModelSHA256 != "")) {
				ok = true
			}
		}
		if !ok {
			t.Fatalf("empty provenance %s", g.GapID)
		}
	}
}

func TestScoreMonotonicInWitnesses(t *testing.T) {
	g := evidence.Gap{Kind: KindReferencedMissing}
	var w []Witness
	prev := Score(g, w)
	if prev != 0 {
		t.Fatalf("empty %v", prev)
	}
	kinds := []string{"prose", "document", "log", "prefetch", "evtx", "manifest", "journal", "journal"}
	for i, k := range kinds {
		w = append(w, Witness{ID: "w" + strconv.Itoa(i), SourceKind: k})
		s := Score(g, w)
		if s < prev {
			t.Fatalf("decreased at %d: %v -> %v", i, prev, s)
		}
		prev = s
	}
	dup := append([]Witness(nil), w...)
	dup = append(dup, Witness{ID: "w0", SourceKind: "prose"})
	if Score(g, dup) < prev {
		t.Fatal("duplicate lowered score")
	}
}

func makeRenames(base time.Time, n int, step time.Duration, vol, ext string) []RenameEvent {
	out := make([]RenameEvent, n)
	for i := 0; i < n; i++ {
		name := "file" + strconv.Itoa(i) + ext
		out[i] = RenameEvent{
			When:    base.Add(time.Duration(i) * step),
			Path:    "/data/" + name,
			New:     name,
			NewExt:  ext,
			Volume:  vol,
			Witness: "usn",
			ChunkID: "u1",
		}
	}
	return out
}

func corpusGapInput() Input {
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	var cadence []CadencePoint
	for i := 0; i < 5; i++ {
		cadence = append(cadence, CadencePoint{Stream: "auth.log", At: base.Add(time.Duration(i) * time.Minute), Cadence: time.Minute, Witness: "syslog", ChunkID: "l"})
	}
	cadence = append(cadence, CadencePoint{Stream: "auth.log", At: base.Add(4*time.Minute + 6*time.Hour), Cadence: time.Minute, Witness: "syslog", ChunkID: "l"})
	return Input{
		Assertions: NewAssertionIndex([]Assertion{{
			Subject: "/docs/missing.xlsx", Witness: "report.docx", SourceKind: "document", ChunkID: "c-rm", When: base,
		}}, PathOptions{}),
		Journal: []JournalEntry{{
			Path: "/orphan/deleted.bin", Op: "delete", When: base, Witness: "$UsnJrnl", ChunkID: "j",
		}},
		Sequences: []SequencePoint{
			{Stream: "app.evtx", RecordID: 1, Witness: "evtx", ChunkID: "e"},
			{Stream: "app.evtx", RecordID: 2, Witness: "evtx", ChunkID: "e"},
			{Stream: "app.evtx", RecordID: 5, Witness: "evtx", ChunkID: "e"},
		},
		Cadence: cadence,
		Collected: NewCollectedIndex([]CollectedFile{{
			Path: "/bin/tool.exe", Hash: "deadbeef",
		}}, nil, nil),
		Manifest: []ManifestFile{{
			Path: "/bin/tool.exe", SHA256: "cafebabe", Witness: "catfish", ChunkID: "m",
		}},
		Renames: makeRenames(base, 200, time.Millisecond, "C:", ".locked"),
		Notes:   []string{"/C:/README_DECRYPT.txt"},
		Entropy: []EntropySample{{
			Path: "/docs/secret.txt", DeclaredExt: ".txt", Entropy: 7.95, Witness: "w", ChunkID: "ent",
		}},
		Clock: testClock(),
	}
}
