package qdrant

import (
	"strings"

	"github.com/armorking/sepia/internal/index"
)

const DefaultCardinalityLimit = 64

type Filter struct {
	Must    []Condition `json:"must,omitempty"`
	Should  []Condition `json:"should,omitempty"`
	MustNot []Condition `json:"must_not,omitempty"`
}

type Condition struct {
	Key   string `json:"key,omitempty"`
	Match *Match `json:"match,omitempty"`
	Range *Range `json:"range,omitempty"`
}

type Match struct {
	Value string   `json:"value,omitempty"`
	Any   []string `json:"any,omitempty"`
}

type Range struct {
	Gte *int64 `json:"gte,omitempty"`
	Lte *int64 `json:"lte,omitempty"`
}

type TranslateResult struct {
	Filter     *Filter
	PostFilter bool
}

func Translate(q index.Query) TranslateResult {
	return TranslateWithLimit(q, DefaultCardinalityLimit)
}

func TranslateWithLimit(q index.Query, limit int) TranslateResult {
	limit = firstPositive(limit, DefaultCardinalityLimit)
	f := &Filter{}
	appendDate(f, q)
	appendMatchAny(f, "source_type", q.SourceTypes)
	post := appendEntities(f, q.Entities, limit)
	appendKeywords(f, q.Keywords)
	if filterEmpty(f) {
		return TranslateResult{PostFilter: post}
	}
	return TranslateResult{Filter: f, PostFilter: post}
}

func appendDate(f *Filter, q index.Query) {
	if q.From == nil && q.To == nil {
		return
	}
	r := &Range{}
	if q.From != nil {
		v := q.From.UTC().UnixMilli()
		r.Gte = &v
	}
	if q.To != nil {
		v := q.To.UTC().UnixMilli()
		r.Lte = &v
	}
	f.Must = append(f.Must, Condition{Key: "event_date_start", Range: r})
}

func appendEntities(f *Filter, entities []string, limit int) bool {
	if len(entities) == 0 {
		return false
	}
	if len(entities) > limit {
		return true
	}
	appendMatchAny(f, "entities", entities)
	return false
}

func appendMatchAny(f *Filter, key string, values []string) {
	c := matchAny(key, values)
	if c == nil {
		return
	}
	f.Must = append(f.Must, *c)
}

func appendKeywords(f *Filter, keywords []string) {
	for _, kw := range keywords {
		if kw == "" {
			continue
		}
		toks := tokenize(kw)
		if len(toks) == 0 {
			continue
		}
		if strings.HasPrefix(kw, "-") && len(kw) > 1 {
			f.MustNot = append(f.MustNot, *matchAny("tokens", toks))
			continue
		}
		f.Should = append(f.Should, *matchAny("tokens", toks))
	}
}

func matchAny(key string, values []string) *Condition {
	values = nonempty(values)
	if len(values) == 0 {
		return nil
	}
	if len(values) == 1 {
		return matchValue(key, values[0])
	}
	return &Condition{Key: key, Match: &Match{Any: values}}
}

func matchValue(key, value string) *Condition {
	return &Condition{Key: key, Match: &Match{Value: value}}
}

func nonempty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func filterEmpty(f *Filter) bool {
	return f == nil || (len(f.Must) == 0 && len(f.Should) == 0 && len(f.MustNot) == 0)
}
