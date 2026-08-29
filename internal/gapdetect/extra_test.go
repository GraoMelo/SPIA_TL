package gapdetect

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

func TestNormalizePathTable(t *testing.T) {
	cases := []struct {
		in   string
		opt  PathOptions
		want string
	}{
		{"", PathOptions{}, ""},
		{`\\?\C:\Windows\a.txt`, PathOptions{}, "c:/windows/a.txt"},
		{`%SystemRoot%\Temp\x`, PathOptions{}, "c:/windows/temp/x"},
		{`C:\Users\user\file.TXT`, PathOptions{CaseSensitive: true}, "C:/Users/user/file.TXT"},
		{`\\?\UNC\server\share\f`, PathOptions{}, "//server/share/f"},
		{"a//b///c", PathOptions{}, "a/b/c"},
	}
	for _, tc := range cases {
		got := NormalizePath(tc.in, tc.opt)
		if got != tc.want {
			t.Fatalf("%q -> %q want %q", tc.in, got, tc.want)
		}
	}
	hash := NormalizeSubject(Assertion{Subject: "ABCDef", SubjectKind: "hash"}, PathOptions{})
	if hash != "abcdef" {
		t.Fatalf("hash %q", hash)
	}
}

func TestNoiseMatchers(t *testing.T) {
	if !matchesTempFile("/x/~$invoice.docx") || !matchesTempFile("foo.tmp") || !matchesTempFile("Thumbs.db") {
		t.Fatal("temp")
	}
	if matchesTempFile("/docs/a.xlsx") {
		t.Fatal("xlsx is not temp")
	}
	if !matchesCodeRef(Assertion{CodeRef: true}) || !matchesCodeRef(Assertion{SourceKind: "code"}) {
		t.Fatal("code")
	}
	if matchesAllowlist("/a", Allowlist{}) || matchesAllowlist("/a", Allowlist{Prefixes: []string{"", "  "}}) {
		t.Fatal("empty allowlist")
	}
	c := NewCollectedIndex(nil, []string{"C:"}, []string{"host1"})
	if !matchesUncollectedVolume("D:", c) || matchesUncollectedVolume("", c) {
		t.Fatal("volume")
	}
	if !matchesUncollectedHost("other", c) || matchesUncollectedHost("", c) {
		t.Fatal("host")
	}
}

func TestReferencedMissingPresentAndHash(t *testing.T) {
	in := Input{
		Assertions: NewAssertionIndex([]Assertion{{
			Subject: "aaaaaaaa", SubjectKind: "hash", Witness: "d", SourceKind: "document", ChunkID: "c",
		}}, PathOptions{}),
		Collected: NewCollectedIndex([]CollectedFile{{Path: "/f", Hash: "aaaaaaaa"}}, nil, nil),
	}
	r := runAll(t, in)
	if len(gapsOf(r, KindReferencedMissing)) != 0 {
		t.Fatal("hash present")
	}
	in2 := Input{
		Assertions: NewAssertionIndex([]Assertion{{
			Subject: "/docs/a.xlsx", Witness: "d", SourceKind: "document", ChunkID: "c",
		}}, PathOptions{}),
		Collected: NewCollectedIndex([]CollectedFile{{Path: "/docs/a.xlsx", Hash: "x"}}, nil, nil),
	}
	if len(gapsOf(runAll(t, in2), KindReferencedMissing)) != 0 {
		t.Fatal("path present")
	}
}

func TestReferencedMissingTempAndCode(t *testing.T) {
	in := Input{
		Assertions: NewAssertionIndex([]Assertion{
			{Subject: "/tmp/foo.tmp", Witness: "d", SourceKind: "document", ChunkID: "c"},
			{Subject: "/src/path.go", Witness: "d", SourceKind: "code", ChunkID: "c2"},
		}, PathOptions{}),
	}
	if len(gapsOf(runAll(t, in), KindReferencedMissing)) != 0 {
		t.Fatal("noise leaked")
	}
}

func TestJournalOrphanPresentAndEmpty(t *testing.T) {
	in := Input{
		Journal: []JournalEntry{
			{Path: "", Op: "create", Witness: "usn", ChunkID: "j"},
			{Path: "/have.exe", Op: "delete", Witness: "usn", ChunkID: "j2"},
			{Path: "/have.exe", Op: "create", Witness: "usn", ChunkID: "j3"},
		},
		Collected: NewCollectedIndex([]CollectedFile{{Path: "/have.exe", Hash: "a"}}, nil, nil),
	}
	if len(gapsOf(runAll(t, in), KindJournalOrphan)) != 0 {
		t.Fatal("present journal")
	}
}

func TestSequenceGapDuplicatesAndContiguous(t *testing.T) {
	pts := []SequencePoint{
		{Stream: "s", RecordID: 1, Witness: "e", ChunkID: "c"},
		{Stream: "s", RecordID: 1, Witness: "e", ChunkID: "c"},
		{Stream: "s", RecordID: 2, Witness: "e", ChunkID: "c"},
		{Stream: "s", RecordID: 3, Witness: "e", ChunkID: "c"},
	}
	if len(gapsOf(runAll(t, Input{Sequences: pts}), KindSequenceGap)) != 0 {
		t.Fatal("contiguous")
	}
}

func TestHashMismatchMatchAndMissing(t *testing.T) {
	in := Input{
		Collected: NewCollectedIndex([]CollectedFile{{Path: "/bin/tool.exe", Hash: "aaaa"}}, nil, nil),
		Manifest: []ManifestFile{
			{Path: "/bin/tool.exe", SHA256: "aaaa", Witness: "m", ChunkID: "c"},
			{Path: "/bin/absent.exe", SHA256: "bbbb", Witness: "m", ChunkID: "c"},
		},
	}
	if len(gapsOf(runAll(t, in), KindHashMismatch)) != 0 {
		t.Fatal("match or missing")
	}
}

func TestEntropyShiftFiresOnText(t *testing.T) {
	in := Input{Entropy: []EntropySample{{
		Path: "/n.txt", DeclaredExt: ".txt", Entropy: 7.91, Witness: "w", ChunkID: "c",
	}}}
	gs := gapsOf(runAll(t, in), KindEntropyShift)
	if len(gs) != 1 {
		t.Fatalf("got %d", len(gs))
	}
}

func TestShannon(t *testing.T) {
	if Shannon(nil) != 0 {
		t.Fatal("empty")
	}
	if Shannon([]byte{1, 1, 1, 1}) != 0 {
		t.Fatal("constant")
	}
	var b [256]byte
	for i := range b {
		b[i] = byte(i)
	}
	h := Shannon(b[:])
	if h < 7.99 {
		t.Fatalf("uniform %v", h)
	}
}

func TestScoreFallbackAndClamp(t *testing.T) {
	g := evidence.Gap{Witnesses: []string{"a", "b"}}
	if Score(g, nil) <= 0 {
		t.Fatal("fallback")
	}
	if clamp01(-1) != 0 || clamp01(2) != 1 || clamp01(0.5) != 0.5 {
		t.Fatal("clamp")
	}
}

func TestDefaultDetectorsSorted(t *testing.T) {
	ds := DefaultDetectors()
	if len(ds) != 9 {
		t.Fatalf("len %d", len(ds))
	}
	for i := 1; i < len(ds); i++ {
		if ds[i-1].ID() > ds[i].ID() {
			t.Fatalf("unsorted %s %s", ds[i-1].ID(), ds[i].ID())
		}
	}
}

func TestRunNilClockAndDetectorError(t *testing.T) {
	r, err := Run(context.Background(), Input{
		Assertions: NewAssertionIndex([]Assertion{{Subject: "/z", Witness: "w", SourceKind: "document", ChunkID: "c"}}, PathOptions{}),
	}, []Detector{referencedMissing{}, boom{}})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err %v", err)
	}
	if len(r.Gaps) == 0 {
		t.Fatal("partial gaps")
	}
	if !r.GeneratedAt.IsZero() {
		t.Fatal("nil clock")
	}
}

type boom struct{}

func (boom) ID() string { return "zzz_boom" }
func (boom) Detect(context.Context, Input) ([]evidence.Gap, error) {
	return nil, errors.New("boom")
}

func TestRunCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Run(ctx, Input{Clock: testClock()}, DefaultDetectors())
	if err == nil {
		t.Fatal("expected cancel")
	}
}

func TestDetectorsHonorContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	in := prepareInput(Input{
		Assertions: NewAssertionIndex([]Assertion{{Subject: "/x", Witness: "w", SourceKind: "document", ChunkID: "c"}}, PathOptions{}),
		Journal:    []JournalEntry{{Path: "/x", Witness: "j", ChunkID: "c"}},
		Sequences:  []SequencePoint{{Stream: "s", RecordID: 1, Witness: "e", ChunkID: "c"}},
		Cadence:    []CadencePoint{{Stream: "s", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Witness: "l", ChunkID: "c"}},
		Manifest:   []ManifestFile{{Path: "/x", SHA256: "aa", Witness: "m", ChunkID: "c"}},
		Renames:    []RenameEvent{{Path: "/x", Witness: "u", ChunkID: "c"}},
		Entropy:    []EntropySample{{Path: "/x", DeclaredExt: ".txt", Entropy: 8, Witness: "w", ChunkID: "c"}},
	})
	dets := []Detector{referencedMissing{}, journalOrphan{}, sequenceGap{}, temporalHole{}, hashMismatch{}, massRename{}, entropyShift{}, ransomware{}}
	for _, d := range dets {
		if _, err := d.Detect(ctx, in); err == nil {
			t.Fatalf("%s ignored cancel", d.ID())
		}
	}
}

func TestSliceEventsCiting(t *testing.T) {
	ev := SliceEvents{
		{Evidence: "see /docs/a.xlsx", Summary: "x"},
		{Summary: "other"},
		{Entities: []evidence.Entity{{Value: "/z", Norm: "/z"}}},
	}
	got, err := ev.Citing(context.Background(), "/docs/a.xlsx")
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d %v", len(got), err)
	}
	got, err = ev.Citing(context.Background(), "/z")
	if err != nil || len(got) != 1 {
		t.Fatalf("entity %d %v", len(got), err)
	}
	got, err = ev.Citing(context.Background(), "")
	if err != nil || len(got) != 0 {
		t.Fatal("empty subject")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ev.Citing(ctx, "/z"); err == nil {
		t.Fatal("cancel")
	}
}

func TestRansomwareCompositeDetect(t *testing.T) {
	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	in := Input{
		Renames:   makeRenames(base, 200, time.Millisecond, "C:", ".locked"),
		Notes:     []string{"README_DECRYPT.txt"},
		ShadowOps: []ShadowEvent{{Kind: "vss_delete", When: base, Witness: "evtx", ChunkID: "s", Volume: "C:"}},
	}
	r := runAll(t, in)
	gs := gapsOf(r, KindRansomware)
	if len(gs) != 1 {
		t.Fatalf("got %d", len(gs))
	}
	if gs[0].Confidence < DefaultRansomwareThreshold {
		t.Fatalf("score %v", gs[0].Confidence)
	}
	if len(r.Ransomware) != 1 {
		t.Fatal("finding")
	}
}

func TestRansomwareSignalsNegative(t *testing.T) {
	if unknownExtBurst(nil) || compressibleHighEntropy(nil) || massMagicMismatch(nil) || ransomNotePresent(nil) {
		t.Fatal("empty")
	}
	if unknownExtBurst([]RenameEvent{{NewExt: ".docx", New: "a.docx"}}) {
		t.Fatal("known ext")
	}
	if compressibleHighEntropy([]EntropySample{{DeclaredExt: ".zip", Entropy: 8}}) {
		t.Fatal("zip")
	}
	if magicMismatch(".txt", "hello") || magicMismatch(".docx", "PK\x03\x04") {
		t.Fatal("magic ok")
	}
	if !magicMismatch("docx", "XXXX") {
		t.Fatal("mismatch")
	}
	if matchesRansomNoteName("photo.jpg") || !matchesRansomNoteName("how-to-recover.html") {
		t.Fatal("note")
	}
	if isKnownExt("locked") || !isKnownExt("PDF") {
		t.Fatal("known")
	}
	if isCompressedExt("") || !isCompressedExt("PNG") {
		t.Fatal("compressed")
	}
	if expectedMagic(".bin") != "" {
		t.Fatal("no magic")
	}
}

func TestMatchesTemporalHoleCadence(t *testing.T) {
	if matchesTemporalHole(time.Hour, time.Minute, 6*time.Hour) {
		t.Fatal("below min")
	}
	if matchesTemporalHole(6*time.Hour, 6*time.Hour, 6*time.Hour) {
		t.Fatal("cadence*2")
	}
	if !matchesTemporalHole(6*time.Hour, time.Minute, 6*time.Hour) {
		t.Fatal("should fire")
	}
}

func TestEnvOverrideAndExtOf(t *testing.T) {
	p := NormalizePath("%CUSTOM%\\a", PathOptions{Env: map[string]string{"%CUSTOM%": "D:/x"}})
	if p != "d:/x/a" {
		t.Fatalf("got %q", p)
	}
	if extOf("noext") != "" || extOf("a.") != "" || extOf(`C:\a.B`) != ".b" {
		t.Fatal("extOf")
	}
	if baseName("foo") != "foo" {
		t.Fatal("base")
	}
}

func TestMassRenameBelowMin(t *testing.T) {
	base := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	r := runAll(t, Input{Renames: makeRenames(base, 199, time.Millisecond, "", ".docx")})
	if len(gapsOf(r, KindMassRename)) != 0 {
		t.Fatal("199")
	}
}

func TestHostNotCollected(t *testing.T) {
	in := Input{
		Assertions: NewAssertionIndex([]Assertion{{
			Subject: "/docs/a.xlsx", Witness: "d", SourceKind: "document", ChunkID: "c", Host: "other",
		}}, PathOptions{}),
		Collected: NewCollectedIndex(nil, nil, []string{"host1"}),
	}
	if len(gapsOf(runAll(t, in), KindReferencedMissing)) != 0 {
		t.Fatal("host")
	}
}

func TestKindAbsentAndJoinErr(t *testing.T) {
	if kindAbsent(KindReferencedMissing) != true || kindAbsent(KindRansomware) != false {
		t.Fatal("absent")
	}
	if joinErr(nil) != nil {
		t.Fatal("nil join")
	}
}

func TestAttachEventsNoReader(t *testing.T) {
	g := evidence.Gap{Subject: "/x"}
	got := attachEvents(context.Background(), g, Input{})
	if got.Subject != "/x" {
		t.Fatal("passthrough")
	}
}

func TestRansomwareSubjectFallback(t *testing.T) {
	if ransomwareSubject(Input{}) != "collection" {
		t.Fatal("empty")
	}
	if ransomwareSubject(Input{ShadowOps: []ShadowEvent{{Volume: "E:"}}}) != "E:" {
		t.Fatal("shadow vol")
	}
	in := Input{Renames: makeRenames(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 200, time.Millisecond, "C:", ".locked")}
	a, b := ransomwareWindow(in)
	if a.IsZero() || b.IsZero() {
		t.Fatal("window")
	}
	a, b = ransomwareWindow(Input{ShadowOps: []ShadowEvent{{When: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}}})
	if a.IsZero() {
		t.Fatal("shadow window")
	}
}

func TestAssertionsFromSignalsEmpty(t *testing.T) {
	as := assertionsFromSignals(SignalSet{}, Input{})
	if len(as) != 1 {
		t.Fatal("fallback assertion")
	}
}

func TestCollectedFileLookup(t *testing.T) {
	c := NewCollectedIndex([]CollectedFile{{Path: "/a", Hash: "Ab"}}, []string{""}, []string{""})
	if !c.HasPath("/a") || !c.HasHash("ab") {
		t.Fatal("lookup")
	}
	f, ok := c.File("/a")
	if !ok || f.Path != "/a" {
		t.Fatal("file")
	}
	if c.scopedVol || c.scopedHost {
		t.Fatal("empty scope tokens")
	}
}

func TestObserveS2FromNewName(t *testing.T) {
	var rs []RenameEvent
	for i := 0; i < 20; i++ {
		rs = append(rs, RenameEvent{New: "f.xyzab", NewExt: ""})
	}
	if !unknownExtBurst(rs) {
		t.Fatal("ext from name")
	}
}
