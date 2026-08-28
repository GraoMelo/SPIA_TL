package golden

import (
	"testing"
)

func TestGoldenSuiteWellFormed(t *testing.T) {
	qs, err := Suite()
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 200 {
		t.Fatalf("len=%d", len(qs))
	}
	s, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	docs := map[string]struct{}{}
	for _, id := range DocIDs(s) {
		docs[id] = struct{}{}
	}
	seenID := map[string]struct{}{}
	seenQ := map[string]struct{}{}
	for _, q := range qs {
		if q.ID == "" || q.Class == "" || q.Query == "" {
			t.Fatalf("incomplete %+v", q)
		}
		if _, ok := seenID[q.ID]; ok {
			t.Fatalf("dup id %s", q.ID)
		}
		seenID[q.ID] = struct{}{}
		if _, ok := seenQ[q.Query]; ok {
			t.Fatalf("dup query %s", q.Query)
		}
		seenQ[q.Query] = struct{}{}
		if len(q.Relevant) == 0 {
			t.Fatalf("no relevant for %s", q.ID)
		}
		for _, doc := range q.Relevant {
			if _, ok := docs[doc]; !ok {
				t.Fatalf("missing doc %s for %s", doc, q.ID)
			}
		}
	}
}

func TestQueryTextDefault(t *testing.T) {
	if queryText("other", 0) == "" {
		t.Fatal("empty")
	}
}
