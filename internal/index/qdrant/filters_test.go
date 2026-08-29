package qdrant

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/index"
)

func TestFilterTranslationTable(t *testing.T) {
	from := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2021, 6, 15, 12, 0, 0, 0, time.UTC)
	fromMs := from.UnixMilli()
	toMs := to.UnixMilli()
	vec := []float32{0.1, 0.2}

	cases := []struct {
		name  string
		q     index.Query
		limit int
		post  bool
		want  *Filter
	}{
		{name: "01 empty", q: index.Query{}},
		{name: "02 text only", q: index.Query{Text: "credentials"}},
		{name: "03 vector only", q: index.Query{Vector: vec}},
		{name: "04 topk only", q: index.Query{TopK: 7}},
		{
			name: "05 from only",
			q:    index.Query{From: &from},
			want: mustRange(fromMs, 0, true, false),
		},
		{
			name: "06 to only",
			q:    index.Query{To: &to},
			want: mustRange(0, toMs, false, true),
		},
		{
			name: "07 from and to",
			q:    index.Query{From: &from, To: &to},
			want: mustRange(fromMs, toMs, true, true),
		},
		{name: "08 empty entities", q: index.Query{Entities: []string{}}},
		{name: "09 nil entities", q: index.Query{Entities: nil}},
		{
			name: "10 one entity",
			q:    index.Query{Entities: []string{"alice"}},
			want: mustMatch("entities", "alice"),
		},
		{
			name: "11 two entities any",
			q:    index.Query{Entities: []string{"alice", "bob"}},
			want: mustMatchAny("entities", []string{"alice", "bob"}),
		},
		{name: "12 empty source types", q: index.Query{SourceTypes: []string{}}},
		{
			name: "13 one source type",
			q:    index.Query{SourceTypes: []string{"evtx"}},
			want: mustMatch("source_type", "evtx"),
		},
		{
			name: "14 three source types",
			q:    index.Query{SourceTypes: []string{"evtx", "json", "csv"}},
			want: mustMatchAny("source_type", []string{"evtx", "json", "csv"}),
		},
		{
			name: "15 one keyword should",
			q:    index.Query{Keywords: []string{"CVE-2026-1"}},
			want: &Filter{Should: []Condition{*matchAny("tokens", []string{"CVE", "2026", "1"})}},
		},
		{
			name: "16 two keywords should",
			q:    index.Query{Keywords: []string{"alpha", "beta"}},
			want: &Filter{Should: []Condition{*matchValue("tokens", "alpha"), *matchValue("tokens", "beta")}},
		},
		{
			name: "17 minus keyword must_not",
			q:    index.Query{Keywords: []string{"-noise"}},
			want: &Filter{MustNot: []Condition{*matchValue("tokens", "noise")}},
		},
		{
			name: "18 mixed should and must_not",
			q:    index.Query{Keywords: []string{"keep", "-drop"}},
			want: &Filter{
				Should:  []Condition{*matchValue("tokens", "keep")},
				MustNot: []Condition{*matchValue("tokens", "drop")},
			},
		},
		{
			name: "19 dates source entity must combo",
			q: index.Query{
				From:        &from,
				To:          &to,
				SourceTypes: []string{"evtx"},
				Entities:    []string{"host1"},
			},
			want: &Filter{Must: []Condition{
				{Key: "event_date_start", Range: &Range{Gte: &fromMs, Lte: &toMs}},
				*matchValue("source_type", "evtx"),
				*matchValue("entities", "host1"),
			}},
		},
		{
			name: "20 dates plus keyword must should",
			q:    index.Query{From: &from, Keywords: []string{"token"}},
			want: &Filter{
				Must:   []Condition{{Key: "event_date_start", Range: &Range{Gte: &fromMs}}},
				Should: []Condition{*matchValue("tokens", "token")},
			},
		},
		{
			name: "21 entity plus minus keyword",
			q:    index.Query{Entities: []string{"alice"}, Keywords: []string{"-spam"}},
			want: &Filter{
				Must:    []Condition{*matchValue("entities", "alice")},
				MustNot: []Condition{*matchValue("tokens", "spam")},
			},
		},
		{
			name: "22 must should must_not together",
			q: index.Query{
				SourceTypes: []string{"log"},
				Keywords:    []string{"login", "-debug"},
			},
			want: &Filter{
				Must:    []Condition{*matchValue("source_type", "log")},
				Should:  []Condition{*matchValue("tokens", "login")},
				MustNot: []Condition{*matchValue("tokens", "debug")},
			},
		},
		{
			name: "23 empty keyword skipped",
			q:    index.Query{Keywords: []string{"", "keep", ""}},
			want: &Filter{Should: []Condition{*matchValue("tokens", "keep")}},
		},
		{
			name:  "24 cardinality overflow postfilter",
			q:     index.Query{From: &from, Entities: []string{"a", "b", "c"}},
			limit: 2,
			post:  true,
			want:  mustRange(fromMs, 0, true, false),
		},
		{
			name:  "25 cardinality at limit stays in filter",
			q:     index.Query{Entities: []string{"a", "b"}},
			limit: 2,
			want:  mustMatchAny("entities", []string{"a", "b"}),
		},
	}
	if len(cases) != 25 {
		t.Fatalf("need 25 cases, got %d", len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := TranslateWithLimit(tc.q, tc.limit)
			if got.PostFilter != tc.post {
				t.Fatalf("post=%v want %v", got.PostFilter, tc.post)
			}
			assertFilter(t, got.Filter, tc.want)
		})
	}
}

func TestFilterOpenEndedRange(t *testing.T) {
	from := time.Date(2019, 5, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2019, 5, 2, 0, 0, 0, 0, time.UTC)
	onlyFrom := Translate(index.Query{From: &from})
	if onlyFrom.Filter == nil || len(onlyFrom.Filter.Must) != 1 || onlyFrom.Filter.Must[0].Range == nil {
		t.Fatalf("from: %+v", onlyFrom.Filter)
	}
	if onlyFrom.Filter.Must[0].Range.Gte == nil || onlyFrom.Filter.Must[0].Range.Lte != nil {
		t.Fatalf("from bounds %+v", onlyFrom.Filter.Must[0].Range)
	}
	if *onlyFrom.Filter.Must[0].Range.Gte != from.UnixMilli() {
		t.Fatalf("gte=%d", *onlyFrom.Filter.Must[0].Range.Gte)
	}
	onlyTo := Translate(index.Query{To: &to})
	if onlyTo.Filter == nil || onlyTo.Filter.Must[0].Range.Lte == nil || onlyTo.Filter.Must[0].Range.Gte != nil {
		t.Fatalf("to bounds %+v", onlyTo.Filter)
	}
	if *onlyTo.Filter.Must[0].Range.Lte != to.UnixMilli() {
		t.Fatalf("lte=%d", *onlyTo.Filter.Must[0].Range.Lte)
	}
}

func mustRange(gte, lte int64, hasGte, hasLte bool) *Filter {
	r := &Range{}
	if hasGte {
		r.Gte = &gte
	}
	if hasLte {
		r.Lte = &lte
	}
	return &Filter{Must: []Condition{{Key: "event_date_start", Range: r}}}
}

func mustMatch(key, value string) *Filter {
	return &Filter{Must: []Condition{*matchValue(key, value)}}
}

func mustMatchAny(key string, values []string) *Filter {
	return &Filter{Must: []Condition{*matchAny(key, values)}}
}

func assertFilter(t *testing.T, got, want *Filter) {
	t.Helper()
	gb, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	wb, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(gb) != string(wb) {
		t.Fatalf("got %s want %s", gb, wb)
	}
}
