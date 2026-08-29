package index

import "testing"

func TestWireTextValidUnchanged(t *testing.T) {
	t.Parallel()
	in := "CVE-2026-1234"
	if WireText(in) != in {
		t.Fatal(WireText(in))
	}
}

func TestWireTextReplacesInvalid(t *testing.T) {
	t.Parallel()
	in := "ok\xff\xfe end"
	got := WireText(in)
	if got == in {
		t.Fatal("expected replacement")
	}
	if WireText(got) != got {
		t.Fatal("not idempotent")
	}
}
