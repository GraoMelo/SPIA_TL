package timeline

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/timeline/dateparse"
)

type Options struct {
	Clock      evidence.Clock
	DatePolicy string
	Classifier evidence.Classifier
	Tagger     evidence.Tagger
	Embedder   evidence.Embedder
}

type typeHit struct {
	Type     string
	RuleID   string
	Conf     float64
	Kind     string
	ModelID  string
	ModelSHA string
}

func Extract(ctx context.Context, chunk evidence.Chunk, doc evidence.Document, opts Options) []evidence.Event {
	if ctx.Err() != nil {
		return nil
	}
	dctx := dateparse.Context{
		FileModTime: doc.ModTime,
		FileName:    doc.SourcePath,
		DatePolicy:  opts.DatePolicy,
	}
	dates := dateparse.ParseAll(chunk.Text, dctx)
	if len(dates) == 0 {
		return nil
	}
	hits := EvaluateEventTypes(newEvctx(chunk.Text))
	if len(hits) == 0 {
		hits = fallbackTypes(ctx, chunk.Text, opts)
	}
	ents := catalogEntities(chunk.Text)
	ents = append(ents, tagEntities(ctx, chunk.Text, opts.Tagger)...)
	return materialize(chunk, dates, hits, ents)
}

func fallbackTypes(ctx context.Context, text string, opts Options) []typeHit {
	if hits := classifyModel(ctx, text, opts.Classifier); len(hits) > 0 {
		return hits
	}
	return []typeHit{{Type: "document_reference", RuleID: "event.document_reference", Conf: 0.4, Kind: "rule"}}
}

func classifyModel(ctx context.Context, text string, c evidence.Classifier) []typeHit {
	if c == nil || ctx.Err() != nil {
		return nil
	}
	labels, err := c.Classify(ctx, []string{text})
	if err != nil || len(labels) == 0 {
		return nil
	}
	best := labels[0]
	for _, lab := range labels[1:] {
		if lab.Confidence > best.Confidence {
			best = lab
		}
	}
	if best.Name == "" {
		return nil
	}
	if best.Confidence > 0.6 {
		best.Confidence = 0.6
	}
	return []typeHit{{Type: best.Name, Conf: best.Confidence, Kind: "model", ModelID: c.ModelID()}}
}

func materialize(chunk evidence.Chunk, dates []dateparse.Candidate, hits []typeHit, ents []evidence.Entity) []evidence.Event {
	seen := map[string]struct{}{}
	out := make([]evidence.Event, 0, len(dates)*len(hits))
	for _, d := range dates {
		for _, h := range hits {
			ev := buildEvent(chunk, d, h, ents)
			if ev.EventID == "" {
				continue
			}
			if _, ok := seen[ev.EventID]; ok {
				continue
			}
			seen[ev.EventID] = struct{}{}
			out = append(out, ev)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].DateStart.Equal(out[j].DateStart) {
			return out[i].DateStart.Before(out[j].DateStart)
		}
		return out[i].EventID < out[j].EventID
	})
	return out
}

func buildEvent(chunk evidence.Chunk, d dateparse.Candidate, h typeHit, ents []evidence.Entity) evidence.Event {
	ruleID := d.RuleID
	if h.RuleID != "" {
		ruleID = d.RuleID + "|" + h.RuleID
	}
	conf := h.Conf
	if d.Ambiguous {
		conf *= 0.5
	}
	tz := d.TZSource
	if tz == "" {
		tz = "assumed_utc"
	}
	summary := excerpt(chunk.Text, d.SpanStart, d.SpanEnd)
	return evidence.Event{
		EventID:    evidence.EventID(chunk.ChunkID, ruleID, h.Type, d.Time),
		DocID:      chunk.DocID,
		ChunkID:    chunk.ChunkID,
		DateStart:  d.Time.UTC(),
		Precision:  d.Precision,
		TZSource:   tz,
		EventType:  h.Type,
		Entities:   ents,
		Summary:    summary,
		Evidence:   summary,
		Confidence: conf,
		Provenance: []evidence.Provenance{{
			Kind:         h.Kind,
			RuleID:       ruleID,
			ModelID:      h.ModelID,
			ModelSHA256:  h.ModelSHA,
			ChunkID:      chunk.ChunkID,
			YearInferred: d.YearInferred,
		}},
	}
}

func excerpt(text string, start, end int) string {
	if start < 0 || end > len(text) || start >= end {
		return clip(text, 240)
	}
	lineStart := start
	for lineStart > 0 && text[lineStart-1] != '\n' {
		lineStart--
	}
	lineEnd := end
	for lineEnd < len(text) && text[lineEnd] != '\n' {
		lineEnd++
	}
	return clip(strings.TrimSpace(text[lineStart:lineEnd]), 240)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

var ipv4Re = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)

func catalogEntities(text string) []evidence.Entity {
	locs := ipv4Re.FindAllStringIndex(text, -1)
	out := make([]evidence.Entity, 0, len(locs))
	for _, loc := range locs {
		v := text[loc[0]:loc[1]]
		out = append(out, evidence.Entity{Type: "ip", Value: v, Norm: v, Start: loc[0], End: loc[1], Confidence: 1})
	}
	return out
}

func tagEntities(ctx context.Context, text string, tagger evidence.Tagger) []evidence.Entity {
	if tagger == nil || ctx.Err() != nil {
		return nil
	}
	all, err := tagger.Tag(ctx, []string{text})
	if err != nil || len(all) == 0 {
		return nil
	}
	return all[0]
}
