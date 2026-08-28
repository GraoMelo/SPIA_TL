package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func TestDocIDHexLowercase(t *testing.T) {
	t.Parallel()
	sum := sha256.Sum256([]byte("sepia"))
	id := DocID(sum[:])
	if len(id) != 64 {
		t.Fatalf("len=%d want 64", len(id))
	}
	if id != hex.EncodeToString(sum[:]) {
		t.Fatalf("got %s", id)
	}
	if id != strings.ToLower(id) {
		t.Fatalf("not lowercase: %s", id)
	}
}

func TestChunkIDOrdinalPadding(t *testing.T) {
	t.Parallel()
	got := ChunkID("abc", 3, 7)
	if got != "abc:3:0007" {
		t.Fatalf("got %q", got)
	}
	var ids []string
	for n := 1; n <= 12; n++ {
		ids = append(ids, ChunkID("d", 1, n))
	}
	for i := 1; i < len(ids); i++ {
		if ids[i-1] >= ids[i] {
			t.Fatalf("not ordered: %s >= %s", ids[i-1], ids[i])
		}
	}
	last := ChunkID("d", 1, 9999)
	if last != "d:1:9999" {
		t.Fatalf("got %q", last)
	}
}

func TestNormalizeTextIdempotent(t *testing.T) {
	t.Parallel()
	cases := []string{
		"",
		"\r\n",
		"\r\n\r\n",
		"a",
		"  a  ",
		"a\tb",
		"a  \t  b",
		"café",
		"cafe\u0301",
		"line1\r\nline2",
		"  line  \r\n  two\t  ",
		"a\u00A0b",
		"A\u00A0\u00A0B",
		"windows\\path\\file.txt",
		"MiXeD Case HASH abcDEF",
		"\t\t",
		"foo\n\nbar",
		"  \n  x  \n  ",
		"CVE-2026-1234",
		strings.Repeat(" ab", 50),
	}
	if len(cases) != 20 {
		t.Fatalf("want 20 cases, got %d", len(cases))
	}
	for _, c := range cases {
		n1 := NormalizeText(c)
		n2 := NormalizeText(n1)
		if n1 != n2 {
			t.Fatalf("not idempotent %q -> %q -> %q", c, n1, n2)
		}
	}
}

func TestNormalizeTextNFC(t *testing.T) {
	t.Parallel()
	nfd := norm.NFD.String("café")
	nfc := norm.NFC.String("café")
	if nfd == nfc {
		t.Fatal("expected NFD != NFC source")
	}
	if !utf8.ValidString(nfd) {
		t.Fatal("nfd invalid")
	}
	id1 := ContentID(NormalizeText(nfd))
	id2 := ContentID(NormalizeText(nfc))
	if id1 != id2 {
		t.Fatalf("ContentID diverged: %s vs %s", id1, id2)
	}
}

func TestEventIDStable(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	first := EventID("abc:1:0001", "rule.auth", "auth_failure", start)
	for i := 0; i < 1000; i++ {
		got := EventID("abc:1:0001", "rule.auth", "auth_failure", start)
		if got != first {
			t.Fatalf("iter %d diverged", i)
		}
	}
	if len(first) != 64 {
		t.Fatalf("len=%d", len(first))
	}
}

func TestGapIDStable(t *testing.T) {
	t.Parallel()
	a := GapID("referenced_missing", "/docs/a.xlsx")
	b := GapID("referenced_missing", "/docs/a.xlsx")
	if a != b || len(a) != 64 {
		t.Fatalf("a=%s b=%s", a, b)
	}
}

func TestNormalizeTextCRLFAndNBSP(t *testing.T) {
	t.Parallel()
	if got := NormalizeText(""); got != "" {
		t.Fatalf("empty: %q", got)
	}
	if got := NormalizeText("\r\n"); got != "" {
		t.Fatalf("crlf: %q", got)
	}
	got := NormalizeText("a\u00A0\u00A0b")
	if got != "a b" {
		t.Fatalf("nbsp: %q", got)
	}
	got = NormalizeText("a\tb   c")
	if got != "a b c" {
		t.Fatalf("tabs: %q", got)
	}
}

func TestFixedClock(t *testing.T) {
	t.Parallel()
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	c := FixedClock{T: ts}
	if !c.Now().Equal(ts) {
		t.Fatalf("got %v", c.Now())
	}
}

func TestSystemClockUTC(t *testing.T) {
	t.Parallel()
	now := SystemClock{}.Now()
	if now.Location() != time.UTC {
		t.Fatalf("loc=%v", now.Location())
	}
}
