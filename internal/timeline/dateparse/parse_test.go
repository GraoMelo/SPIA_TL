package dateparse

import (
	"testing"
	"time"
)

func TestDateRulesTable(t *testing.T) {
	ctx := Context{FileModTime: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	utc := func(y int, m time.Month, d, h, mi, s int) time.Time {
		return time.Date(y, m, d, h, mi, s, 0, time.UTC)
	}
	cases := []struct {
		in   string
		want time.Time
		prec string
		tz   string
	}{
		{"2026-03-04T15:04:05Z", utc(2026, 3, 4, 15, 4, 5), "second", "explicit"},
		{"2026-03-04T15:04:05.123Z", utc(2026, 3, 4, 15, 4, 5).Add(123 * time.Millisecond), "second", "explicit"},
		{"2026-03-04T15:04:05+00:00", utc(2026, 3, 4, 15, 4, 5), "second", "explicit"},
		{"2026-03-04T15:04:05-03:00", utc(2026, 3, 4, 18, 4, 5), "second", "explicit"},
		{"2026-03-04T15:04:05.123456789Z", utc(2026, 3, 4, 15, 4, 5).Add(123456789 * time.Nanosecond), "second", "explicit"},
		{"2026-03-04T15:04:05", utc(2026, 3, 4, 15, 4, 5), "second", "assumed_utc"},
		{"2026-03-04 15:04:05", utc(2026, 3, 4, 15, 4, 5), "second", "assumed_utc"},
		{"2026-03-04", utc(2026, 3, 4, 0, 0, 0), "day", "assumed_utc"},
		{"2026-03", utc(2026, 3, 1, 0, 0, 0), "month", "assumed_utc"},
		{"20260304T150405Z", utc(2026, 3, 4, 15, 4, 5), "second", "explicit"},
		{"Mar  4 15:04:05", utc(2026, 3, 4, 15, 4, 5), "second", "assumed_utc"},
		{"Mar 04 15:04:05", utc(2026, 3, 4, 15, 4, 5), "second", "assumed_utc"},
		{"Jan  1 00:00:00", utc(2026, 1, 1, 0, 0, 0), "second", "assumed_utc"},
		{"Dec 31 23:59:59", utc(2026, 12, 31, 23, 59, 59), "second", "assumed_utc"},
		{"Mar  4 15:04:05 2025", utc(2025, 3, 4, 15, 4, 5), "second", "assumed_utc"},
		{`SystemTime="2026-03-04T15:04:05.1234567Z"`, time.Date(2026, 3, 4, 15, 4, 5, 123456700, time.UTC), "second", "explicit"},
		{"1/15/2026 3:04:05 PM", utc(2026, 1, 15, 15, 4, 5), "second", "assumed_utc"},
		{"15/01/2026 15:04:05", utc(2026, 1, 15, 15, 4, 5), "second", "assumed_utc"},
		{"13/04/2026", utc(2026, 4, 13, 0, 0, 0), "day", "assumed_utc"},
		{"04/13/2026", utc(2026, 4, 13, 0, 0, 0), "day", "assumed_utc"},
		{"12/12/2026", utc(2026, 12, 12, 0, 0, 0), "day", "assumed_utc"},
		{"31/12/2026", utc(2026, 12, 31, 0, 0, 0), "day", "assumed_utc"},
		{"12/31/2026", utc(2026, 12, 31, 0, 0, 0), "day", "assumed_utc"},
		{"2026-02-28", utc(2026, 2, 28, 0, 0, 0), "day", "assumed_utc"},
		{"2024-02-29", utc(2024, 2, 29, 0, 0, 0), "day", "assumed_utc"},
		{"March 4, 2026", utc(2026, 3, 4, 0, 0, 0), "day", "assumed_utc"},
		{"4 March 2026", utc(2026, 3, 4, 0, 0, 0), "day", "assumed_utc"},
		{"Mar 4, 2026", utc(2026, 3, 4, 0, 0, 0), "day", "assumed_utc"},
		{"4th March 2026", utc(2026, 3, 4, 0, 0, 0), "day", "assumed_utc"},
		{"January 1, 2026", utc(2026, 1, 1, 0, 0, 0), "day", "assumed_utc"},
		{"1 January 2026", utc(2026, 1, 1, 0, 0, 0), "day", "assumed_utc"},
		{"4 de março de 2026", utc(2026, 3, 4, 0, 0, 0), "day", "assumed_utc"},
		{"4 de marco de 2026", utc(2026, 3, 4, 0, 0, 0), "day", "assumed_utc"},
		{"1 de janeiro de 2026", utc(2026, 1, 1, 0, 0, 0), "day", "assumed_utc"},
		{"31 de dezembro de 2026", utc(2026, 12, 31, 0, 0, 0), "day", "assumed_utc"},
		{"15 de abril de 2026", utc(2026, 4, 15, 0, 0, 0), "day", "assumed_utc"},
		{"1767225600", utc(2026, 1, 1, 0, 0, 0), "second", "explicit"},
		{"1000000000", time.Unix(1000000000, 0).UTC(), "second", "explicit"},
		{"1767225600000", utc(2026, 1, 1, 0, 0, 0), "second", "explicit"},
		{"1767225600000000", utc(2026, 1, 1, 0, 0, 0), "second", "explicit"},
		{"1767225600000000000", utc(2026, 1, 1, 0, 0, 0), "second", "explicit"},
		{"116444736000000000", utc(1970, 1, 1, 0, 0, 0), "second", "assumed_utc"},
		{"FILETIME 0", utc(1601, 1, 1, 0, 0, 0), "second", "assumed_utc"},
		{"FILETIME:116444736000000000", utc(1970, 1, 1, 0, 0, 0), "second", "assumed_utc"},
		{"MFT 116444736000000000", utc(1970, 1, 1, 0, 0, 0), "second", "assumed_utc"},
		{"PREFETCH 116444736000000000", utc(1970, 1, 1, 0, 0, 0), "second", "assumed_utc"},
		{"11644473600000000", utc(1970, 1, 1, 0, 0, 0), "second", "assumed_utc"},
		{"2026-03-04T15:04", utc(2026, 3, 4, 15, 4, 0), "minute", "assumed_utc"},
		{"2026-12-31T23:59:59Z", utc(2026, 12, 31, 23, 59, 59), "second", "explicit"},
		{"2026-01-01T00:00:00+00:00", utc(2026, 1, 1, 0, 0, 0), "second", "explicit"},
		{"1999-12-31", utc(1999, 12, 31, 0, 0, 0), "day", "assumed_utc"},
		{"2099-01-01", utc(2099, 1, 1, 0, 0, 0), "day", "assumed_utc"},
		{"2026-06-15T12:00:00.1Z", utc(2026, 6, 15, 12, 0, 0).Add(100 * time.Millisecond), "second", "explicit"},
		{"2026-07-04T00:00:00-05:00", utc(2026, 7, 4, 5, 0, 0), "second", "explicit"},
		{"Jun 15 12:00:00", utc(2026, 6, 15, 12, 0, 0), "second", "assumed_utc"},
		{"Feb 28 23:59:59", utc(2026, 2, 28, 23, 59, 59), "second", "assumed_utc"},
		{"Nov  1 01:02:03", utc(2026, 11, 1, 1, 2, 3), "second", "assumed_utc"},
		{"Apr 30 00:00:00", utc(2026, 4, 30, 0, 0, 0), "second", "assumed_utc"},
		{"Aug  8 08:08:08", utc(2026, 8, 8, 8, 8, 8), "second", "assumed_utc"},
		{"Oct 10 10:10:10", utc(2026, 10, 10, 10, 10, 10), "second", "assumed_utc"},
		{"Sep  9 09:09:09", utc(2026, 9, 9, 9, 9, 9), "second", "assumed_utc"},
		{"Jul  4 16:20:00", utc(2026, 7, 4, 16, 20, 0), "second", "assumed_utc"},
		{"May  5 05:05:05", utc(2026, 5, 5, 5, 5, 5), "second", "assumed_utc"},
		{"August 15, 2026", utc(2026, 8, 15, 0, 0, 0), "day", "assumed_utc"},
		{"15 de maio de 2026", utc(2026, 5, 15, 0, 0, 0), "day", "assumed_utc"},
		{"02/28/2026", utc(2026, 2, 28, 0, 0, 0), "day", "assumed_utc"},
		{"28/02/2026", utc(2026, 2, 28, 0, 0, 0), "day", "assumed_utc"},
		{"2026-03-04T15:04:05.0000000Z", utc(2026, 3, 4, 15, 4, 5), "second", "explicit"},
		{"SystemTime='2026-08-01T00:00:00Z'", utc(2026, 8, 1, 0, 0, 0), "second", "explicit"},
		{"134116992000000000", utc(2026, 1, 1, 0, 0, 0), "second", "assumed_utc"},
	}
	if len(cases) < 60 {
		t.Fatalf("need >= 60 cases, got %d", len(cases))
	}
	for _, tc := range cases {
		cands := ParseAll(tc.in, ctx)
		if !hasCandidate(cands, tc.want, tc.prec, tc.tz) {
			t.Errorf("%q: got %s want %s prec=%s tz=%s", tc.in, formatCands(cands), tc.want.UTC().Format(time.RFC3339Nano), tc.prec, tc.tz)
		}
	}
}

func hasCandidate(cands []Candidate, want time.Time, prec, tz string) bool {
	for _, c := range cands {
		if !c.Time.Equal(want.UTC()) {
			continue
		}
		if prec != "" && c.Precision != prec {
			continue
		}
		if tz != "" && c.TZSource != tz {
			continue
		}
		if c.TZSource == "" {
			return false
		}
		return true
	}
	return false
}

func formatCands(cands []Candidate) string {
	out := ""
	for i, c := range cands {
		if i > 0 {
			out += "; "
		}
		out += c.Time.UTC().Format(time.RFC3339Nano) + "/" + c.Precision + "/" + c.TZSource + "/" + c.RuleID
	}
	if out == "" {
		return "<none>"
	}
	return out
}

func TestFiletimeConversion(t *testing.T) {
	cases := []struct {
		ft   uint64
		want time.Time
	}{
		{0, time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)},
		{116444736000000000, time.Unix(0, 0).UTC()},
		{134116992000000000, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		got := FiletimeToTime(tc.ft)
		if !got.Equal(tc.want) {
			t.Fatalf("FiletimeToTime(%d)=%s want %s", tc.ft, got, tc.want)
		}
	}
	max := FiletimeToTime(0x7FFFFFFFFFFFFFFF)
	if max.Year() < 1601 || max.Year() > 40000 {
		t.Fatalf("max FILETIME year %d", max.Year())
	}
	wk := WebKitToTime(11644473600000000)
	if !wk.Equal(time.Unix(0, 0).UTC()) {
		t.Fatalf("webkit epoch %s", wk)
	}
	if !WebKitToTime(0).Equal(time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("webkit zero")
	}
}

func TestSlashPolicyAndInvalid(t *testing.T) {
	amb := ParseAll("03/04/2026", Context{})
	if len(amb) != 2 {
		t.Fatalf("ambiguous: %s", formatCands(amb))
	}
	dmy := ParseAll("03/04/2026", Context{DatePolicy: "dmy"})
	if len(dmy) != 1 || !dmy[0].Time.Equal(time.Date(2026, 4, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("dmy policy: %s", formatCands(dmy))
	}
	mdy := ParseAll("03/04/2026", Context{DatePolicy: "mdy"})
	if len(mdy) != 1 || !mdy[0].Time.Equal(time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("mdy policy: %s", formatCands(mdy))
	}
	if cands := ParseAll("32/13/2026", Context{}); len(cands) != 0 {
		t.Fatalf("invalid slash: %s", formatCands(cands))
	}
	leap := ParseAll("2026-02-29", Context{})
	for _, c := range leap {
		if c.Precision == "day" && c.Time.Day() == 29 {
			t.Fatalf("invalid leap day: %s", formatCands(leap))
		}
	}
}

func TestSyslogNoYearWithoutContext(t *testing.T) {
	if cands := ParseAll("Mar  4 15:04:05", Context{}); len(cands) != 0 {
		t.Fatalf("expected no guess, got %s", formatCands(cands))
	}
	cands := ParseAll("Mar  4 15:04:05", Context{FileName: "auth-2024-03.log"})
	if len(cands) != 1 || cands[0].Time.Year() != 2024 || !cands[0].YearInferred {
		t.Fatalf("filename year: %s inferred=%v", formatCands(cands), len(cands) > 0 && cands[0].YearInferred)
	}
	nctx := Context{NeighborTimes: []time.Time{time.Date(2023, 5, 1, 0, 0, 0, 0, time.UTC)}}
	nc := ParseAll("Mar  4 15:04:05", nctx)
	if len(nc) != 1 || nc[0].Time.Year() != 2023 {
		t.Fatalf("neighbor year: %s", formatCands(nc))
	}
}

func TestSyslogYearWrap(t *testing.T) {
	ctx := Context{FileModTime: time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)}
	cands := ParseAll("Dec 31 23:59:59", ctx)
	want := time.Date(2025, 12, 31, 23, 59, 59, 0, time.UTC)
	if !hasCandidate(cands, want, "second", "assumed_utc") {
		t.Fatalf("wrap: %s", formatCands(cands))
	}
}

func TestHelperBranches(t *testing.T) {
	if tzSource("host_local") != "host_local" || tzSource("explicit") != "explicit" || tzSource("") != "assumed_utc" {
		t.Fatal("tzSource")
	}
	if _, _, _, ok := parseClock("1:2:3:4"); ok {
		t.Fatal("bad clock parts")
	}
	if _, _, _, ok := parseClock("xx:yy"); ok {
		t.Fatal("non numeric")
	}
	if _, _, _, ok := parseClock("25:00:00"); ok {
		t.Fatal("hour")
	}
	if cands := ParseAll("Mar  4 99:99:99", Context{FileModTime: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}); len(cands) != 0 {
		t.Fatalf("bad syslog clock: %s", formatCands(cands))
	}
	if cands := ParseAll("13.04.2026", Context{}); len(cands) != 1 {
		t.Fatalf("dotted: %s", formatCands(cands))
	}
	if cands := ParseAll("13-04-2026", Context{}); len(cands) != 1 {
		t.Fatalf("dashed: %s", formatCands(cands))
	}
	y, ok := yearFromName("x20261y")
	if ok && (y < 1990 || y > 2100) {
		t.Fatalf("yearFromName %d", y)
	}
	if !plausible(time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)) || plausible(time.Date(1500, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("plausible")
	}
}

func TestAMPMAndTZSource(t *testing.T) {
	cands := ParseAll("1/15/2026 12:04:05 AM", Context{})
	if !hasCandidate(cands, time.Date(2026, 1, 15, 0, 4, 5, 0, time.UTC), "second", "assumed_utc") {
		t.Fatalf("am: %s", formatCands(cands))
	}
	for _, c := range ParseAll("hello 2026-03-04T15:04:05Z world", Context{}) {
		if c.TZSource == "" {
			t.Fatal("empty tz")
		}
	}
}
