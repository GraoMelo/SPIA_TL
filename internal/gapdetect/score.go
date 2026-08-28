package gapdetect

import (
	"sort"
	"strings"

	"github.com/armorking/sepia/internal/evidence"
)

const (
	WeightJournal  = 0.55
	WeightMFT      = 0.50
	WeightManifest = 0.45
	WeightEVTX     = 0.40
	WeightLog      = 0.30
	WeightPrefetch = 0.25
	WeightDocument = 0.18
	WeightProse    = 0.10
	WeightDefault  = 0.12
)

var sourceWeightTable = []struct {
	kind string
	w    float64
}{
	{"journal", WeightJournal},
	{"usn", WeightJournal},
	{"mft", WeightMFT},
	{"manifest", WeightManifest},
	{"evtx", WeightEVTX},
	{"log", WeightLog},
	{"prefetch", WeightPrefetch},
	{"document", WeightDocument},
	{"prose", WeightProse},
}

func sourceWeight(kind string) float64 {
	k := strings.ToLower(kind)
	for _, row := range sourceWeightTable {
		if k == row.kind {
			return row.w
		}
	}
	return WeightDefault
}

// Score returns a deterministic confidence in [0, 1].
// Independent witnesses combine as 1 − Π(1 − w_i) after de-duplication by ID,
// using the documented source-weight table (journal > manifest > log > prose).
// Duplicate IDs do not change the score. Adding a witness never lowers it.
// If w is empty, g.Witnesses are used with default weight.
func Score(g evidence.Gap, w []Witness) float64 {
	w = effectiveWitnesses(g, w)
	if len(w) == 0 {
		return 0
	}
	w = uniqSortedWitnesses(w)
	prod := 1.0
	for _, x := range w {
		wt := clamp01(sourceWeight(x.SourceKind))
		prod *= (1 - wt)
	}
	return clamp01(1 - prod)
}

func effectiveWitnesses(g evidence.Gap, w []Witness) []Witness {
	if len(w) > 0 {
		return w
	}
	if len(g.Witnesses) == 0 {
		return nil
	}
	out := make([]Witness, len(g.Witnesses))
	for i, id := range g.Witnesses {
		out[i] = Witness{ID: id}
	}
	return out
}

func uniqSortedWitnesses(w []Witness) []Witness {
	cp := append([]Witness(nil), w...)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].ID != cp[j].ID {
			return cp[i].ID < cp[j].ID
		}
		return cp[i].SourceKind < cp[j].SourceKind
	})
	out := make([]Witness, 0, len(cp))
	var last string
	for _, x := range cp {
		if x.ID == last {
			continue
		}
		last = x.ID
		out = append(out, x)
	}
	return out
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func CompositeMilli(s SignalSet) int {
	var milli int
	if s.S1 {
		milli += 300
	}
	if s.S2 {
		milli += 200
	}
	if s.S3 {
		milli += 200
	}
	if s.S4 {
		milli += 100
	}
	if s.S5 {
		milli += 150
	}
	if s.S6 {
		milli += 50
	}
	return milli
}

func CompositeScore(s SignalSet) float64 {
	return float64(CompositeMilli(s)) / 1000
}
