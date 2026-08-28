package ingest

import (
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/modelclient"
)

func TestChunkerRespectsSectionBoundary(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	doc := evidence.Document{DocID: "sec"}
	parsed := ParsedDoc{Sections: []Section{
		{Title: "Alpha", Page: 1, Kind: "text", Blocks: []Block{{Text: "alpha body one"}}},
		{Title: "Beta", Page: 1, Kind: "text", Blocks: []Block{{Text: "beta body two"}}},
		{Title: "Gamma", Page: 1, Kind: "text", Blocks: []Block{{Text: "gamma body three"}}},
	}}
	chunks, err := DefaultChunker{}.Chunk(doc, parsed)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 3 {
		t.Fatalf("len=%d", len(chunks))
	}
	for i, title := range []string{"Alpha", "Beta", "Gamma"} {
		if chunks[i].Section != title {
			t.Fatalf("chunk %d section %q", i, chunks[i].Section)
		}
		for j, other := range []string{"Alpha", "Beta", "Gamma"} {
			if i != j && strings.Contains(strings.ToLower(chunks[i].Text), strings.ToLower(other)+" body") {
				t.Fatalf("chunk %d crossed into %s", i, other)
			}
		}
	}
}

func TestChunkerTableRowPerChunk(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	blocks := make([]Block, 10)
	for i := 0; i < 10; i++ {
		blocks[i] = Block{Text: "row," + strings.Repeat("x", i+1), ByteStart: int64(i * 8), ByteEnd: int64(i*8 + 7)}
	}
	header := blocks[0].Text
	doc := evidence.Document{DocID: "tbl"}
	parsed := ParsedDoc{Sections: []Section{{
		Title: header, Page: 1, Kind: "table", Header: header, Blocks: blocks,
	}}}
	chunks, err := DefaultChunker{}.Chunk(doc, parsed)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 11 {
		t.Fatalf("got %d want 11", len(chunks))
	}
}

func TestChunkerLongLineTruncated(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	line := strings.Repeat("x", longLineLimit+16)
	doc := evidence.Document{DocID: "long"}
	parsed := ParsedDoc{Sections: []Section{{
		Title: "log", Page: 1, Kind: "text", Blocks: []Block{{Text: line}},
	}}}
	chunks, err := DefaultChunker{}.Chunk(doc, parsed)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 1 {
		t.Fatalf("len=%d", len(chunks))
	}
	if !strings.Contains(chunks[0].Text, truncMarker) {
		t.Fatal("marker")
	}
	if !strings.Contains(chunks[0].Section, "truncated") {
		t.Fatalf("section %q", chunks[0].Section)
	}
}

func TestChunkerDropsEmpty(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	doc := evidence.Document{DocID: "empty"}
	parsed := ParsedDoc{Sections: []Section{{
		Page: 1, Kind: "text", Blocks: []Block{
			{Text: "  "},
			{Text: ""},
			{Text: "\t"},
			{Text: "hello"},
			{Text: "   \n"},
		},
	}}}
	chunks, err := DefaultChunker{}.Chunk(doc, parsed)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 1 {
		t.Fatalf("len=%d", len(chunks))
	}
	if strings.TrimSpace(chunks[0].Text) != "hello" {
		t.Fatalf("text=%q", chunks[0].Text)
	}
}

func TestChunkerTokenCapAndPack(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	words := make([]string, hardCapTokens+20)
	for i := range words {
		words[i] = "tok"
	}
	doc := evidence.Document{DocID: "cap"}
	parsed := ParsedDoc{Sections: []Section{{
		Page: 1, Kind: "text", Blocks: []Block{{Text: strings.Join(words, " ")}},
	}}}
	chunks, err := DefaultChunker{}.Chunk(doc, parsed)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 1 {
		t.Fatalf("len=%d", len(chunks))
	}
	if tokenCount(chunks[0].Text) > hardCapTokens+2 {
		t.Fatalf("tokens=%d", tokenCount(chunks[0].Text))
	}
	if !strings.Contains(chunks[0].Text, truncMarker) {
		t.Fatal("marker")
	}
	small := make([]Block, 50)
	for i := range small {
		small[i] = Block{Text: strings.Repeat("w ", 10)}
	}
	parsed = ParsedDoc{Sections: []Section{{Page: 0, Kind: "text", Blocks: small}}}
	chunks, err = DefaultChunker{}.Chunk(doc, parsed)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) < 2 {
		t.Fatalf("pack len=%d", len(chunks))
	}
	if got := firstTokens("a b", 10); got != "a b" {
		t.Fatalf("short %q", got)
	}
	if shouldFlush(100, 10) {
		t.Fatal("no flush")
	}
	if !shouldFlush(targetMinTokens, targetMaxTokens) {
		t.Fatal("target flush")
	}
}

func TestMarkdownHeadingAndMboxSplit(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	if _, ok := markdownHeading("####### too many"); ok {
		t.Fatal("too many")
	}
	if _, ok := markdownHeading("#nospace"); ok {
		t.Fatal("no space")
	}
	if _, ok := markdownHeading(""); ok {
		t.Fatal("empty")
	}
	title, ok := markdownHeading("##  Title")
	if !ok || title != "Title" {
		t.Fatalf("%q %v", title, ok)
	}
	secs := splitMarkdownSections([]Block{{Text: "plain"}})
	if len(secs) != 1 {
		t.Fatal("plain")
	}
	secs = splitMbox(nil)
	if len(secs) != 0 {
		t.Fatal("empty mbox")
	}
}
