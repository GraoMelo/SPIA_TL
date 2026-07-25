package filter

import (
	"github.com/armorking/sepia/internal/domain"
	"testing"
)

func TestMatchFieldsTextTags(t *testing.T) {
	e := domain.EventRecord{HostID: "h", User: "root", Description: "Downloaded payload", Tags: []string{"suspicious"}}
	if !Match(e, Query{HostID: "H", User: "ROOT", Text: "payload", Tags: []string{"SUSPICIOUS"}}) {
		t.Fatal("expected match")
	}
	if Match(e, Query{User: "alice"}) {
		t.Fatal("unexpected match")
	}
}
