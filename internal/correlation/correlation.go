package correlation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

type Options struct{ MaxGap time.Duration }

func Episodes(ctx context.Context, events []domain.EventRecord, decisions []domain.FilterDecision, options Options) ([]domain.EpisodeRecord, error) {
	if options.MaxGap <= 0 {
		options.MaxGap = 15 * time.Minute
	}
	selected := map[string]domain.FilterDecision{}
	for _, d := range decisions {
		if d.Selected {
			selected[d.EventID] = d
		}
	}
	var list []marked
	for _, e := range events {
		if d, ok := selected[e.EventID]; ok {
			list = append(list, marked{e, d})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i].e, list[j].e
		if a.TimestampUTC == nil {
			return false
		}
		if b.TimestampUTC == nil {
			return true
		}
		if !a.TimestampUTC.Equal(*b.TimestampUTC) {
			return a.TimestampUTC.Before(*b.TimestampUTC)
		}
		return a.EventID < b.EventID
	})
	type bucket struct {
		key   string
		items []marked
	}
	var buckets []bucket
	last := map[string]int{}
	for _, m := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rules := append([]string(nil), m.d.RuleIDs...)
		sort.Strings(rules)
		key := m.e.HostID + "\x00" + m.e.User + "\x00" + strings.Join(rules, ",")
		idx, ok := last[key]
		if !ok || !near(buckets[idx].items[len(buckets[idx].items)-1].e, m.e, options.MaxGap) {
			buckets = append(buckets, bucket{key: key})
			idx = len(buckets) - 1
			last[key] = idx
		}
		buckets[idx].items = append(buckets[idx].items, m)
	}
	out := make([]domain.EpisodeRecord, 0, len(buckets))
	for _, b := range buckets {
		ep := domain.EpisodeRecord{Title: "Correlated forensic activity", DeterministicScore: 0.7}
		host, user, rules, ids := sets(b.items)
		ep.Hosts, ep.Users, ep.Rules, ep.EventIDs = host, user, rules, ids
		for _, m := range b.items {
			if m.e.TimestampUTC != nil {
				if ep.FirstSeen.IsZero() || m.e.TimestampUTC.Before(ep.FirstSeen) {
					ep.FirstSeen = *m.e.TimestampUTC
				}
				if ep.LastSeen.IsZero() || m.e.TimestampUTC.After(ep.LastSeen) {
					ep.LastSeen = *m.e.TimestampUTC
				}
			}
		}
		ep.EpisodeID = episodeID(b.key, ids)
		if len(ids) == 1 {
			ep.DeterministicScore = .5
		}
		out = append(out, ep)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EpisodeID < out[j].EpisodeID })
	return out, nil
}

func near(a, b domain.EventRecord, gap time.Duration) bool {
	if a.TimestampUTC == nil || b.TimestampUTC == nil {
		return false
	}
	d := b.TimestampUTC.Sub(*a.TimestampUTC)
	return d >= 0 && d <= gap
}
func sets(items []marked) ([]string, []string, []string, []string) {
	h, u, r, ids := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	for _, m := range items {
		if m.e.HostID != "" {
			h[m.e.HostID] = struct{}{}
		}
		if m.e.User != "" {
			u[m.e.User] = struct{}{}
		}
		for _, v := range m.d.RuleIDs {
			r[v] = struct{}{}
		}
		ids[m.e.EventID] = struct{}{}
	}
	return sorted(h), sorted(u), sorted(r), sorted(ids)
}

type marked struct {
	e domain.EventRecord
	d domain.FilterDecision
}

func sorted(s map[string]struct{}) []string {
	out := make([]string, 0, len(s))
	for v := range s {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
func episodeID(key string, ids []string) string {
	s := sha256.Sum256([]byte(key + "\x00" + strings.Join(ids, "\x00")))
	return hex.EncodeToString(s[:])
}
