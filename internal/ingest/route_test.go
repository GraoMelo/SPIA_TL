package ingest

import (
	"testing"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/modelclient"
)

func TestQueueRoutingTable(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	hot := evidence.QueueHot
	st := evidence.QueueStructural
	slow := evidence.QueueSlow
	cases := []struct {
		path string
		q    evidence.Queue
	}{
		{"a.txt", hot},
		{"a.md", hot},
		{"readme.markdown", hot},
		{"a.json", hot},
		{"events.jsonl", hot},
		{"a.csv", hot},
		{"a.tsv", hot},
		{"syslog.log", hot},
		{"index.html", hot},
		{"index.htm", hot},
		{"msg.eml", hot},
		{"export.evtx", hot},
		{"report.docx", st},
		{"sheet.xlsx", st},
		{"deck.pptx", st},
		{"paper.pdf", st},
		{"mail.mbox", st},
		{"note.odt", st},
		{"data.ods", st},
		{"slides.odp", st},
		{"legacy.doc", st},
		{"legacy.xls", st},
		{"legacy.ppt", st},
		{"pic.png", slow},
		{"pic.jpg", slow},
		{"pic.jpeg", slow},
		{"pic.gif", slow},
		{"pic.bmp", slow},
		{"pic.tif", slow},
		{"pic.tiff", slow},
		{"pic.webp", slow},
		{"pic.heic", slow},
		{"a.mp3", slow},
		{"a.wav", slow},
		{"a.flac", slow},
		{"a.ogg", slow},
		{"a.mp4", slow},
		{"a.avi", slow},
		{"a.mkv", slow},
		{"a.mov", slow},
	}
	if len(cases) != 40 {
		t.Fatalf("want 40 cases, got %d", len(cases))
	}
	for _, tc := range cases {
		if got := RouteQueue(tc.path); got != tc.q {
			t.Fatalf("%s: got %s want %s", tc.path, got, tc.q)
		}
	}
}

func TestRouteUnknownDefaultSlow(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	if got := RouteQueue("bin.unknown"); got != evidence.QueueSlow {
		t.Fatalf("got %s", got)
	}
	if sourceType("x") != "raw" {
		t.Fatal("raw")
	}
	if sourceType("a.TXT") != "txt" {
		t.Fatal("txt")
	}
}
