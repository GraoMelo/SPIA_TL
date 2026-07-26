package normalize

import (
	"context"
	"github.com/armorking/sepia/internal/parser"
	"testing"
)

func TestStableIDAndUnknownTimestamp(t *testing.T) {
	raw := parser.RawEvent{ArtifactID: "a", ParserID: "p", Line: 2, TimestampOriginal: "Jul 24 10:00:00", Description: "x"}
	a, err := Event(context.Background(), Context{HostID: "h", OperationID: "one"}, raw)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Event(context.Background(), Context{HostID: "h", OperationID: "two"}, raw)
	if err != nil {
		t.Fatal(err)
	}
	if a.EventID != b.EventID || a.TimestampUTC != nil || a.TimestampOriginal == "" || a.NormalizationState != "timestamp_unknown" {
		t.Fatalf("events: %#v %#v", a, b)
	}
}
