package filter

import (
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestMatchRejectsTextAndTags(t *testing.T) {
	e := domain.EventRecord{Description: "alpha", Tags: []string{"known"}}
	if Match(e, Query{Text: "missing"}) || Match(e, Query{Tags: []string{"missing"}}) {
		t.Fatal("unexpected match")
	}
}
