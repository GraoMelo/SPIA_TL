package gapdetect

import (
	"sort"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

func makeGap(kind, subject string, as []Assertion, in Input) evidence.Gap {
	as = sortAssertions(as)
	wits := witnessesOf(as)
	first, last := spanOf(as, nil)
	g := evidence.Gap{
		GapID:      evidence.GapID(kind, subject),
		Kind:       kind,
		Subject:    subject,
		FirstSeen:  first,
		LastSeen:   last,
		Witnesses:  idsOf(wits),
		Absent:     kindAbsent(kind),
		Provenance: provenanceOf(kind, as),
	}
	g.Confidence = Score(g, wits)
	_ = in
	return g
}

func kindAbsent(kind string) bool {
	switch kind {
	case KindHashMismatch, KindMassRename, KindEntropyShift, KindRansomware:
		return false
	default:
		return true
	}
}

func provenanceOf(kind string, as []Assertion) []evidence.Provenance {
	chunk := ""
	if len(as) > 0 {
		chunk = as[0].ChunkID
	}
	return []evidence.Provenance{{
		Kind:    "rule",
		RuleID:  "gap." + kind,
		ChunkID: chunk,
	}}
}

func witnessesOf(as []Assertion) []Witness {
	out := make([]Witness, 0, len(as))
	for _, a := range as {
		id := a.Witness
		if id == "" {
			id = a.ChunkID
		}
		if id == "" {
			id = a.Subject
		}
		out = append(out, Witness{ID: id, SourceKind: a.SourceKind})
	}
	return out
}

func idsOf(w []Witness) []string {
	w = uniqSortedWitnesses(w)
	out := make([]string, len(w))
	for i, x := range w {
		out[i] = x.ID
	}
	return out
}

func sortAssertions(as []Assertion) []Assertion {
	out := append([]Assertion(nil), as...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Witness != out[j].Witness {
			return out[i].Witness < out[j].Witness
		}
		if out[i].ChunkID != out[j].ChunkID {
			return out[i].ChunkID < out[j].ChunkID
		}
		return out[i].Subject < out[j].Subject
	})
	return out
}

func spanOf(as []Assertion, evs []evidence.Event) (time.Time, time.Time) {
	var first, last time.Time
	for _, a := range as {
		first, last = touchTime(first, last, a.When)
	}
	for _, e := range evs {
		first, last = touchTime(first, last, e.DateStart)
		if e.DateEnd != nil {
			first, last = touchTime(first, last, *e.DateEnd)
		}
	}
	return first, last
}

func touchTime(first, last, t time.Time) (time.Time, time.Time) {
	if t.IsZero() {
		return first, last
	}
	if first.IsZero() || t.Before(first) {
		first = t
	}
	if last.IsZero() || t.After(last) {
		last = t
	}
	return first, last
}

func sortGaps(g []evidence.Gap) {
	sort.Slice(g, func(i, j int) bool {
		if g[i].GapID != g[j].GapID {
			return g[i].GapID < g[j].GapID
		}
		if g[i].Kind != g[j].Kind {
			return g[i].Kind < g[j].Kind
		}
		return g[i].Subject < g[j].Subject
	})
}
