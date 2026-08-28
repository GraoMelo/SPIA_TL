package gapdetect

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

type ransomware struct{}

func (ransomware) ID() string { return KindRansomware }

func (ransomware) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sig := observeSignals(in)
	score := CompositeScore(sig)
	if score < in.RansomwareThreshold {
		return nil, nil
	}
	subject := ransomwareSubject(in)
	as := assertionsFromSignals(sig, in)
	g := makeGap(KindRansomware, subject, as, in)
	g.Confidence = score
	g.FirstSeen, g.LastSeen = ransomwareWindow(in)
	return []evidence.Gap{g}, nil
}

func observeSignals(in Input) SignalSet {
	var s SignalSet
	s.S1, _, _ = anyBurst(in.Renames)
	s.S2 = unknownExtBurst(in.Renames)
	s.S3 = compressibleHighEntropy(in.Entropy)
	s.S4 = massMagicMismatch(in.Magic)
	s.S5 = ransomNotePresent(in.Notes)
	s.S6 = len(in.ShadowOps) > 0
	return s
}

func anyBurst(rs []RenameEvent) (bool, time.Time, time.Time) {
	groups := groupRenames(rs)
	vols := make([]string, 0, len(groups))
	for v := range groups {
		vols = append(vols, v)
	}
	sort.Strings(vols)
	for _, v := range vols {
		ok, a, b := burstIn(groups[v], massRenameWindow, massRenameMin)
		if ok {
			return true, a, b
		}
	}
	return false, time.Time{}, time.Time{}
}

func unknownExtBurst(rs []RenameEvent) bool {
	counts := map[string]int{}
	for _, r := range rs {
		ext := strings.ToLower(r.NewExt)
		if ext == "" {
			ext = extOf(r.New)
		}
		if ext == "" || isKnownExt(ext) {
			continue
		}
		counts[ext]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if counts[k] >= unknownExtMin {
			return true
		}
	}
	return false
}

func compressibleHighEntropy(samples []EntropySample) bool {
	var sum float64
	var n int
	for _, s := range samples {
		if s.AlreadyCompressed || isCompressedExt(s.DeclaredExt) {
			continue
		}
		sum += s.Entropy
		n++
	}
	if n == 0 {
		return false
	}
	return sum/float64(n) > entropyLimit
}

func massMagicMismatch(samples []MagicSample) bool {
	n := 0
	for _, s := range samples {
		if magicMismatch(s.Ext, s.Magic) {
			n++
		}
	}
	return n >= massMagicMin
}

func ransomNotePresent(names []string) bool {
	for _, n := range names {
		if matchesRansomNoteName(n) {
			return true
		}
	}
	return false
}

func matchesRansomNoteName(name string) bool {
	n := strings.ToLower(baseName(name))
	return hasRansomToken(n) && hasNoteExt(n)
}

func hasRansomToken(n string) bool {
	tokens := []string{"readme", "decrypt", "ransom", "recover", "how_to", "how-to", "restore_files"}
	for _, t := range tokens {
		if strings.Contains(n, t) {
			return true
		}
	}
	return false
}

func hasNoteExt(n string) bool {
	return strings.HasSuffix(n, ".txt") || strings.HasSuffix(n, ".html") || strings.HasSuffix(n, ".hta") || strings.HasSuffix(n, ".md")
}

var knownExts = []string{
	".txt", ".log", ".csv", ".json", ".xml", ".html", ".htm", ".md",
	".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".pdf",
	".jpg", ".jpeg", ".png", ".gif", ".bmp", ".tif", ".tiff", ".webp",
	".zip", ".rar", ".7z", ".gz", ".bz2", ".xz", ".tar",
	".exe", ".dll", ".sys", ".msi", ".bat", ".ps1", ".cmd",
	".mp3", ".mp4", ".avi", ".mkv", ".wav", ".flac",
	".ini", ".cfg", ".conf", ".dat", ".bin", ".iso",
	".evtx", ".pf", ".reg", ".lnk",
}

func isKnownExt(ext string) bool {
	ext = strings.ToLower(ext)
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	for _, e := range knownExts {
		if ext == e {
			return true
		}
	}
	return false
}

var magicTable = []struct {
	ext   string
	magic string
}{
	{".docx", "PK"},
	{".xlsx", "PK"},
	{".pptx", "PK"},
	{".zip", "PK"},
	{".pdf", "%PDF"},
	{".png", "\x89PNG"},
	{".jpg", "\xff\xd8"},
	{".jpeg", "\xff\xd8"},
}

func magicMismatch(ext, magic string) bool {
	ext = strings.ToLower(ext)
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	want := expectedMagic(ext)
	if want == "" {
		return false
	}
	return !strings.HasPrefix(magic, want)
}

func expectedMagic(ext string) string {
	for _, r := range magicTable {
		if r.ext == ext {
			return r.magic
		}
	}
	return ""
}

func ransomwareSubject(in Input) string {
	vols := map[string]struct{}{}
	for _, r := range in.Renames {
		v := r.Volume
		if v == "" {
			v = "default"
		}
		vols[v] = struct{}{}
	}
	keys := sortedKeys(vols)
	if len(keys) > 0 {
		return keys[0]
	}
	if len(in.ShadowOps) > 0 && in.ShadowOps[0].Volume != "" {
		return in.ShadowOps[0].Volume
	}
	return "collection"
}

func ransomwareWindow(in Input) (time.Time, time.Time) {
	ok, a, b := anyBurst(in.Renames)
	if ok {
		return a, b
	}
	var first, last time.Time
	for _, r := range in.Renames {
		first, last = touchTime(first, last, r.When)
	}
	for _, s := range in.ShadowOps {
		first, last = touchTime(first, last, s.When)
	}
	return first, last
}

func assertionsFromSignals(s SignalSet, in Input) []Assertion {
	type row struct {
		on   bool
		id   string
		kind string
	}
	rows := []row{
		{s.S1, "S1", "journal"},
		{s.S2, "S2", "journal"},
		{s.S3, "S3", "document"},
		{s.S4, "S4", "document"},
		{s.S5, "S5", "document"},
		{s.S6, "S6", "evtx"},
	}
	var as []Assertion
	for _, r := range rows {
		if !r.on {
			continue
		}
		as = append(as, Assertion{Witness: r.id, SourceKind: r.kind, ChunkID: strings.ToLower(r.id)})
	}
	if len(as) == 0 {
		as = append(as, Assertion{Witness: "ransomware", SourceKind: "journal"})
	}
	_ = in
	return as
}
