package gapdetect

import (
	"context"
	"sort"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

type temporalHole struct{}

func (temporalHole) ID() string { return KindTemporalHole }

func (temporalHole) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	groups := groupCadence(in.Cadence)
	streams := make([]string, 0, len(groups))
	for s := range groups {
		streams = append(streams, s)
	}
	sort.Strings(streams)
	var gaps []evidence.Gap
	for _, stream := range streams {
		if err := ctx.Err(); err != nil {
			return gaps, err
		}
		pts := groups[stream]
		sort.Slice(pts, func(i, j int) bool { return pts[i].At.Before(pts[j].At) })
		cadence := time.Duration(0)
		if len(pts) > 0 {
			cadence = pts[0].Cadence
		}
		for i := 1; i < len(pts); i++ {
			delta := pts[i].At.Sub(pts[i-1].At)
			if !matchesTemporalHole(delta, cadence, in.TemporalHoleMin) {
				continue
			}
			sub := stream + "|" + pts[i-1].At.UTC().Format(time.RFC3339) + "|" + pts[i].At.UTC().Format(time.RFC3339)
			as := []Assertion{{
				Subject:    sub,
				Witness:    pts[i].Witness,
				When:       pts[i-1].At,
				SourceKind: "log",
				ChunkID:    pts[i].ChunkID,
			}}
			g := makeGap(KindTemporalHole, sub, as, in)
			g.FirstSeen = pts[i-1].At
			g.LastSeen = pts[i].At
			gaps = append(gaps, g)
		}
	}
	return gaps, nil
}

func groupCadence(pts []CadencePoint) map[string][]CadencePoint {
	m := make(map[string][]CadencePoint)
	for _, p := range pts {
		m[p.Stream] = append(m[p.Stream], p)
	}
	return m
}

func matchesTemporalHole(delta, cadence, minHole time.Duration) bool {
	if delta < minHole {
		return false
	}
	if cadence > 0 && delta <= cadence*2 {
		return false
	}
	return true
}
