package timeline

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

type TimelineQuery struct {
	From, To      *time.Time
	Types         []string
	Entities      []string
	DocIDs        []string
	MinConf       float64
	RulesOnly     bool
	Order         string
	Limit, Offset int
}

type Bucket struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	Count int       `json:"count"`
	Unit  string    `json:"unit"`
}

type Timeline struct {
	Clock    evidence.Clock
	Embedder evidence.Embedder
	events   []evidence.Event
	seen     map[string]struct{}
	dirty    bool
}

func New(clock evidence.Clock) *Timeline {
	return &Timeline{Clock: clock, seen: map[string]struct{}{}}
}

func (t *Timeline) Add(evs ...evidence.Event) {
	if t.seen == nil {
		t.seen = map[string]struct{}{}
	}
	for _, e := range evs {
		if e.EventID == "" {
			continue
		}
		if _, ok := t.seen[e.EventID]; ok {
			continue
		}
		if e.TZSource == "" {
			e.TZSource = "assumed_utc"
		}
		if len(e.Provenance) == 0 {
			continue
		}
		t.seen[e.EventID] = struct{}{}
		t.events = append(t.events, e)
		t.dirty = true
	}
}

func (t *Timeline) freeze() {
	if !t.dirty {
		return
	}
	sort.SliceStable(t.events, func(i, j int) bool {
		if !t.events[i].DateStart.Equal(t.events[j].DateStart) {
			return t.events[i].DateStart.Before(t.events[j].DateStart)
		}
		return t.events[i].EventID < t.events[j].EventID
	})
	t.dirty = false
}

func (t *Timeline) Query(ctx context.Context, q TimelineQuery) ([]evidence.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.freeze()
	lo, hi := t.rangeBounds(q.From, q.To)
	out := collectRange(t.events[lo:hi], q)
	return pageEvents(out, q.Offset, q.Limit), nil
}

func collectRange(window []evidence.Event, q TimelineQuery) []evidence.Event {
	need := 0
	if q.Limit > 0 {
		need = q.Offset + q.Limit
	}
	if q.Order == "desc" {
		return collectDesc(window, q, need)
	}
	out := make([]evidence.Event, 0, hintCap(window, need))
	for _, e := range window {
		if !queryAccept(e, q) {
			continue
		}
		out = append(out, e)
		if need > 0 && len(out) >= need {
			break
		}
	}
	return out
}

func collectDesc(window []evidence.Event, q TimelineQuery, need int) []evidence.Event {
	out := make([]evidence.Event, 0, hintCap(window, need))
	for i := len(window) - 1; i >= 0; i-- {
		e := window[i]
		if !queryAccept(e, q) {
			continue
		}
		out = append(out, e)
		if need > 0 && len(out) >= need {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].DateStart.Equal(out[j].DateStart) {
			return out[i].DateStart.After(out[j].DateStart)
		}
		return out[i].EventID < out[j].EventID
	})
	return out
}

func hintCap(window []evidence.Event, need int) int {
	if need > 0 && need < len(window) {
		return need
	}
	if len(window) > 1024 {
		return 1024
	}
	return len(window)
}

func (t *Timeline) Buckets(ctx context.Context, q TimelineQuery, unit string) ([]Bucket, error) {
	q.Order = "asc"
	q.Limit = 0
	q.Offset = 0
	events, err := t.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	if unit == "" {
		unit = "day"
	}
	return assembleBuckets(events, q.From, q.To, unit), nil
}

func (t *Timeline) rangeBounds(from, to *time.Time) (int, int) {
	lo, hi := 0, len(t.events)
	if from != nil {
		lo = sort.Search(len(t.events), func(i int) bool {
			return !t.events[i].DateStart.Before(*from)
		})
	}
	if to != nil {
		hi = sort.Search(len(t.events), func(i int) bool {
			return t.events[i].DateStart.After(*to)
		})
	}
	if lo > hi {
		return 0, 0
	}
	return lo, hi
}

func queryAccept(e evidence.Event, q TimelineQuery) bool {
	return queryMatchesType(e, q.Types) &&
		queryMatchesDoc(e, q.DocIDs) &&
		queryMatchesEntity(e, q.Entities) &&
		queryMatchesConf(e, q.MinConf) &&
		queryMatchesRulesOnly(e, q.RulesOnly)
}

func queryMatchesType(e evidence.Event, types []string) bool {
	if len(types) == 0 {
		return true
	}
	for _, typ := range types {
		if e.EventType == typ {
			return true
		}
	}
	return false
}

func queryMatchesDoc(e evidence.Event, docs []string) bool {
	if len(docs) == 0 {
		return true
	}
	for _, d := range docs {
		if e.DocID == d {
			return true
		}
	}
	return false
}

func queryMatchesEntity(e evidence.Event, ents []string) bool {
	if len(ents) == 0 {
		return true
	}
	want := make(map[string]struct{}, len(ents))
	for _, s := range ents {
		want[strings.ToLower(s)] = struct{}{}
	}
	for _, ent := range e.Entities {
		key := strings.ToLower(ent.Norm)
		if key == "" {
			key = strings.ToLower(ent.Value)
		}
		if _, ok := want[key]; ok {
			return true
		}
	}
	return false
}

func queryMatchesConf(e evidence.Event, min float64) bool {
	return e.Confidence >= min
}

func queryMatchesRulesOnly(e evidence.Event, rulesOnly bool) bool {
	if !rulesOnly {
		return true
	}
	if len(e.Provenance) == 0 {
		return false
	}
	for _, p := range e.Provenance {
		if p.Kind == "model" {
			return false
		}
	}
	return true
}

func pageEvents(in []evidence.Event, offset, limit int) []evidence.Event {
	if offset < 0 {
		offset = 0
	}
	if offset >= len(in) {
		return []evidence.Event{}
	}
	in = in[offset:]
	if limit > 0 && limit < len(in) {
		in = in[:limit]
	}
	return in
}

func assembleBuckets(events []evidence.Event, from, to *time.Time, unit string) []Bucket {
	counts := map[int64]int{}
	for _, e := range events {
		s := truncateUnit(e.DateStart, unit)
		counts[s.Unix()]++
	}
	keys := bucketKeys(counts, from, to, unit)
	out := make([]Bucket, 0, len(keys))
	for _, k := range keys {
		start := time.Unix(k, 0).UTC()
		out = append(out, Bucket{
			Start: start,
			End:   nextUnit(start, unit),
			Count: counts[k],
			Unit:  unit,
		})
	}
	return out
}

func bucketKeys(counts map[int64]int, from, to *time.Time, unit string) []int64 {
	if from != nil && to != nil {
		var keys []int64
		for t := truncateUnit(*from, unit); !t.After(*to); t = nextUnit(t, unit) {
			keys = append(keys, t.Unix())
			if nextUnit(t, unit).Equal(t) {
				break
			}
		}
		return keys
	}
	keys := make([]int64, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func truncateUnit(t time.Time, unit string) time.Time {
	t = t.UTC()
	switch unit {
	case "hour":
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, time.UTC)
	case "week":
		offset := (int(t.Weekday()) + 6) % 7
		day := t.AddDate(0, 0, -offset)
		return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	default:
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
}

func nextUnit(t time.Time, unit string) time.Time {
	switch unit {
	case "hour":
		return t.Add(time.Hour)
	case "week":
		return t.AddDate(0, 0, 7)
	default:
		return t.AddDate(0, 0, 1)
	}
}
