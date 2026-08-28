package golden

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed queries.json
var raw []byte

type spec struct {
	Schema       int      `json:"schema"`
	Count        int      `json:"count"`
	Classes      []string `json:"classes"`
	DocIDPattern string   `json:"doc_id_pattern"`
}

type Query struct {
	ID       string   `json:"id"`
	Class    string   `json:"class"`
	Query    string   `json:"query"`
	Relevant []string `json:"relevant"`
}

func Suite() ([]Query, error) {
	s, err := loadSpec()
	if err != nil {
		return nil, err
	}
	docs := DocIDs(s)
	out := make([]Query, 0, s.Count)
	for i := 0; i < s.Count; i++ {
		class := s.Classes[i%len(s.Classes)]
		doc := docs[i]
		out = append(out, Query{
			ID:       fmt.Sprintf("q-%04d", i+1),
			Class:    class,
			Query:    queryText(class, i),
			Relevant: []string{doc},
		})
	}
	return out, nil
}

func DocIDs(s spec) []string {
	out := make([]string, s.Count)
	pat := s.DocIDPattern
	if pat == "" {
		pat = "doc-%04d"
	}
	for i := 0; i < s.Count; i++ {
		out[i] = fmt.Sprintf(pat, i+1)
	}
	return out
}

func loadSpec() (spec, error) {
	var s spec
	if err := json.Unmarshal(raw, &s); err != nil {
		return spec{}, err
	}
	if s.Count <= 0 {
		s.Count = 200
	}
	if len(s.Classes) == 0 {
		return spec{}, fmt.Errorf("golden: no classes")
	}
	if s.DocIDPattern == "" {
		s.DocIDPattern = "doc-%04d"
	}
	return s, nil
}

func queryText(class string, i int) string {
	n := i + 1
	switch class {
	case "exact_term":
		return fmt.Sprintf("CVE-2026-%04d", n)
	case "semantic":
		return fmt.Sprintf("exposed credentials in period %d", n)
	case "date_range":
		return fmt.Sprintf("timeline_events 2026-01-01 2026-01-31 slot %d", n)
	case "hybrid":
		return fmt.Sprintf("2026-08-01 host-%d exposed credentials", n)
	case "high_cardinality_entity":
		return fmt.Sprintf("entity user-%d", n)
	default:
		return fmt.Sprintf("class %s item %d", class, n)
	}
}
