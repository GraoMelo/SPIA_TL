package parser

import (
	"context"
	"strings"
	"testing"
)

func TestSystemdUnitParsesSections(t *testing.T) {
	input := "[Unit]\nDescription=My Service\n[Service]\nExecStart=/bin/app\n"
	var events []RawEvent
	p := SystemdUnit{}
	if err := p.Parse(context.Background(), strings.NewReader(input), "ART-001", func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].EventType != "configuration" {
		t.Fatalf("expected configuration, got %s", events[0].EventType)
	}
	if events[1].EventType != "process" {
		t.Fatalf("ExecStart should produce process event, got %s", events[1].EventType)
	}
	if events[1].CommandLine != "/bin/app" {
		t.Fatalf("expected /bin/app, got %s", events[1].CommandLine)
	}
}

func TestSystemdUnitSkipsCommentsAndBlanks(t *testing.T) {
	input := "# comment\n\n[Unit]\n; another comment\nDescription=Test\n"
	p := SystemdUnit{}
	count := 0
	if err := p.Parse(context.Background(), strings.NewReader(input), "ART-001", func(e RawEvent) error {
		count++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 event, got %d", count)
	}
}

func TestSystemdUnitSkipsLinesWithoutEquals(t *testing.T) {
	input := "[Unit]\nbadline\nDescription=OK\n"
	p := SystemdUnit{}
	count := 0
	if err := p.Parse(context.Background(), strings.NewReader(input), "ART-001", func(e RawEvent) error {
		count++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 event, got %d", count)
	}
}

func TestUTMPParsesLoginRecord(t *testing.T) {
	rec := make([]byte, 384)
	rec[0] = 7
	copy(rec[8:40], "pts/0")
	copy(rec[44:76], "alice")
	sec := int64(1721826000)
	rec[340] = byte(sec)
	rec[341] = byte(sec >> 8)
	rec[342] = byte(sec >> 16)
	rec[343] = byte(sec >> 24)
	var events []RawEvent
	p := UTMP{}
	if err := p.Parse(context.Background(), readerFromBytes(rec), "ART-UTMP", func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].User != "alice" || events[0].Outcome != "success" {
		t.Fatalf("unexpected event: %+v", events[0])
	}
}

func TestUTMPParsesFailedLogin(t *testing.T) {
	rec := make([]byte, 384)
	rec[0] = 7
	copy(rec[44:76], "bob")
	copy(rec[8:40], "pts/1")
	var events []RawEvent
	p := UTMP{Failed: true}
	if err := p.Parse(context.Background(), readerFromBytes(rec), "ART-BTMP", func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Outcome != "failure" {
		t.Fatalf("expected failure, got %s", events[0].Outcome)
	}
}

func TestUTMPRejectsInvalidRecordType(t *testing.T) {
	rec := make([]byte, 384)
	rec[0] = 0xFF
	rec[1] = 0xFF
	p := UTMP{}
	if err := p.Parse(context.Background(), readerFromBytes(rec), "ART", func(e RawEvent) error {
		return nil
	}); err == nil {
		t.Fatal("expected invalid type error")
	}
}

func TestUTMPTruncatedRecord(t *testing.T) {
	p := UTMP{}
	if err := p.Parse(context.Background(), strings.NewReader("short"), "ART", func(e RawEvent) error {
		return nil
	}); err == nil {
		t.Fatal("expected truncated record error")
	}
}

func TestJournaldEmptyInput(t *testing.T) {
	p := Journald{}
	count := 0
	err := p.Parse(context.Background(), strings.NewReader(""), "ART-JOURNAL", func(e RawEvent) error {
		count++
		return nil
	})
	if err == nil {
		t.Fatal("expected error for empty journald input")
	}
}

func TestCString(t *testing.T) {
	cases := []struct {
		input []byte
		want  string
	}{
		{[]byte("hello\x00world"), "hello"},
		{[]byte("hello"), "hello"},
		{[]byte("  spaced  \x00"), "spaced"},
		{[]byte(""), ""},
	}
	for _, c := range cases {
		got := cstring(c.input)
		if got != c.want {
			t.Fatalf("cstring(%v) = %q, want %q", c.input, got, c.want)
		}
	}
}

func readerFromBytes(b []byte) *strings.Reader {
	return strings.NewReader(string(b))
}
