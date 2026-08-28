package gapdetect

import (
	"context"
	"sort"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

type massRename struct{}

func (massRename) ID() string { return KindMassRename }

func (massRename) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	groups := groupRenames(in.Renames)
	vols := make([]string, 0, len(groups))
	for v := range groups {
		vols = append(vols, v)
	}
	sort.Strings(vols)
	var gaps []evidence.Gap
	for _, v := range vols {
		ok, start, end := burstIn(groups[v], massRenameWindow, massRenameMin)
		if !ok {
			continue
		}
		as := []Assertion{{
			Subject:    v,
			Witness:    "usn",
			When:       start,
			SourceKind: "journal",
			ChunkID:    groups[v][0].ChunkID,
		}}
		g := makeGap(KindMassRename, v, as, in)
		g.FirstSeen = start
		g.LastSeen = end
		gaps = append(gaps, g)
	}
	return gaps, nil
}

func groupRenames(rs []RenameEvent) map[string][]RenameEvent {
	m := make(map[string][]RenameEvent)
	for _, r := range rs {
		v := r.Volume
		if v == "" {
			v = "default"
		}
		m[v] = append(m[v], r)
	}
	return m
}

func burstIn(rs []RenameEvent, window time.Duration, min int) (bool, time.Time, time.Time) {
	if len(rs) < min {
		return false, time.Time{}, time.Time{}
	}
	cp := append([]RenameEvent(nil), rs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].When.Before(cp[j].When) })
	j := 0
	for i := range cp {
		for cp[i].When.Sub(cp[j].When) > window {
			j++
		}
		if i-j+1 >= min {
			return true, cp[j].When, cp[i].When
		}
	}
	return false, time.Time{}, time.Time{}
}
