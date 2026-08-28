package gapdetect

import (
	"context"
	"sort"
	"strconv"

	"github.com/armorking/sepia/internal/evidence"
)

type sequenceGap struct{}

func (sequenceGap) ID() string { return KindSequenceGap }

func (sequenceGap) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	groups := groupSequences(in.Sequences)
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
		for _, rg := range missingRanges(recordIDs(pts)) {
			sub := stream + "|" + strconv.FormatInt(rg[0], 10) + "-" + strconv.FormatInt(rg[1], 10)
			as := []Assertion{{
				Subject:    sub,
				Witness:    pts[0].Witness,
				When:       pts[0].When,
				SourceKind: "evtx",
				ChunkID:    pts[0].ChunkID,
			}}
			gaps = append(gaps, makeGap(KindSequenceGap, sub, as, in))
		}
	}
	return gaps, nil
}

func groupSequences(pts []SequencePoint) map[string][]SequencePoint {
	m := make(map[string][]SequencePoint)
	for _, p := range pts {
		m[p.Stream] = append(m[p.Stream], p)
	}
	return m
}

func recordIDs(pts []SequencePoint) []int64 {
	ids := make([]int64, len(pts))
	for i, p := range pts {
		ids[i] = p.RecordID
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := ids[:0]
	var last int64
	var have bool
	for _, id := range ids {
		if have && id == last {
			continue
		}
		out = append(out, id)
		last = id
		have = true
	}
	return out
}

func missingRanges(ids []int64) [][2]int64 {
	var ranges [][2]int64
	for i := 1; i < len(ids); i++ {
		if ids[i] > ids[i-1]+1 {
			ranges = append(ranges, [2]int64{ids[i-1] + 1, ids[i] - 1})
		}
	}
	return ranges
}
