package dateparse

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

type Context struct {
	FileModTime   time.Time
	FileName      string
	NeighborTimes []time.Time
	DatePolicy    string
	neighborYears []int
}

type Candidate struct {
	Time         time.Time
	Precision    string
	TZSource     string
	RuleID       string
	Ambiguous    bool
	YearInferred bool
	SpanStart    int
	SpanEnd      int
	Priority     int
}

func ParseAll(text string, ctx Context) []Candidate {
	ctx.neighborYears = yearsFromNeighbors(ctx)
	var raw []Candidate
	for _, r := range dateRules {
		if r.Kind == kindSyslog {
			continue
		}
		raw = append(raw, apply(r, text, ctx)...)
	}
	ctx.neighborYears = mergeYears(ctx.neighborYears, yearsFrom(raw))
	for _, r := range dateRules {
		if r.Kind != kindSyslog {
			continue
		}
		raw = append(raw, apply(r, text, ctx)...)
	}
	return resolveAmbiguity(mergeOverlaps(raw), ctx)
}

func yearsFromNeighbors(ctx Context) []int {
	var dummy []Candidate
	for _, t := range ctx.NeighborTimes {
		dummy = append(dummy, Candidate{Time: t})
	}
	return yearsFrom(dummy)
}

func mergeYears(a, b []int) []int {
	seen := map[int]struct{}{}
	var out []int
	for _, xs := range [][]int{a, b} {
		for _, y := range xs {
			if _, ok := seen[y]; ok {
				continue
			}
			seen[y] = struct{}{}
			out = append(out, y)
		}
	}
	sort.Ints(out)
	return out
}

func apply(r dateRule, text string, ctx Context) []Candidate {
	fn := parsers[r.Kind]
	if fn == nil {
		return nil
	}
	locs := r.Pattern.FindAllStringSubmatchIndex(text, -1)
	out := make([]Candidate, 0, len(locs))
	for _, loc := range locs {
		if len(loc) < 2 || loc[0] < 0 {
			continue
		}
		full := text[loc[0]:loc[1]]
		out = append(out, fn(r, full, loc, text, ctx)...)
	}
	return out
}

func newCand(r dateRule, t time.Time, loc []int, inferred bool) Candidate {
	return Candidate{
		Time:         t.UTC(),
		Precision:    r.Precision,
		TZSource:     tzSource(r.TZPolicy),
		RuleID:       r.ID,
		YearInferred: inferred,
		SpanStart:    loc[0],
		SpanEnd:      loc[1],
		Priority:     r.Priority,
	}
}

func subOrFull(loc []int, text, full string) string {
	if len(loc) >= 4 && loc[2] >= 0 {
		return text[loc[2]:loc[3]]
	}
	return full
}

func parseKindRFC3339(r dateRule, full string, loc []int, text string, _ Context) []Candidate {
	s := subOrFull(loc, text, full)
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t, err = time.Parse(time.RFC3339, s)
	}
	if err != nil {
		t, err = time.Parse("2006-01-02T15:04:05.9999999Z07:00", s)
	}
	if err != nil || !plausible(t) {
		return nil
	}
	c := newCand(r, t, loc, false)
	if t.Location() == time.UTC && !strings.ContainsAny(s, "Z+-") {
		c.TZSource = "assumed_utc"
	}
	return []Candidate{c}
}

var isoLocalLayouts = []string{
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
}

func parseKindISOLocal(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	t, ok := parseWithLayouts(full, isoLocalLayouts)
	if !ok {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindISODate(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	t, err := time.Parse("2006-01-02", full)
	if err != nil || !plausible(t) || t.Format("2006-01-02") != full {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindISOMonth(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	t, err := time.Parse("2006-01", full)
	if err != nil || !plausible(t) || t.Format("2006-01") != full {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindBasicISO(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	layouts := []string{
		"20060102T150405Z07:00",
		"20060102T150405Z",
		"20060102T150405-0700",
		"20060102T150405+0000",
	}
	t, ok := parseWithLayouts(full, layouts)
	if !ok {
		return nil
	}
	c := newCand(r, t, loc, false)
	c.TZSource = "explicit"
	return []Candidate{c}
}

func parseWithLayouts(s string, layouts []string) (time.Time, bool) {
	for _, layout := range layouts {
		t, err := time.Parse(layout, s)
		if err == nil && plausible(t) {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func parseKindSlash(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	return slashCandidates(r, full, loc)
}

func slashCandidates(r dateRule, full string, loc []int) []Candidate {
	sep := '/'
	if strings.ContainsRune(full, '.') && !strings.ContainsRune(full, '/') {
		sep = '.'
	}
	if strings.ContainsRune(full, '-') && !strings.ContainsRune(full, '/') {
		sep = '-'
	}
	parts := strings.Split(full, string(sep))
	if len(parts) != 3 {
		return nil
	}
	a, err1 := strconv.Atoi(parts[0])
	b, err2 := strconv.Atoi(parts[1])
	y, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return nil
	}
	return emitSlash(r, a, b, y, loc)
}

func emitSlash(r dateRule, a, b, y int, loc []int) []Candidate {
	dmyOK := validYMD(y, b, a)
	mdyOK := validYMD(y, a, b)
	switch {
	case a > 12 && dmyOK:
		return []Candidate{slashCand(r, y, b, a, loc, "date.slash.dmy", false)}
	case b > 12 && mdyOK:
		return []Candidate{slashCand(r, y, a, b, loc, "date.slash.mdy", false)}
	case dmyOK && mdyOK && a != b:
		return []Candidate{
			slashCand(r, y, b, a, loc, "date.slash.dmy", true),
			slashCand(r, y, a, b, loc, "date.slash.mdy", true),
		}
	case dmyOK && mdyOK:
		return []Candidate{slashCand(r, y, a, b, loc, "date.slash.same", false)}
	case dmyOK:
		return []Candidate{slashCand(r, y, b, a, loc, "date.slash.dmy", false)}
	case mdyOK:
		return []Candidate{slashCand(r, y, a, b, loc, "date.slash.mdy", false)}
	default:
		return nil
	}
}

func slashCand(r dateRule, y, m, d int, loc []int, id string, amb bool) Candidate {
	c := newCand(r, time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC), loc, false)
	c.RuleID = id
	c.Ambiguous = amb
	return c
}

func parseKindSyslog(r dateRule, full string, loc []int, _ string, ctx Context) []Candidate {
	fields := strings.Fields(full)
	if len(fields) < 3 {
		return nil
	}
	mon, ok := lookupMonth(fields[0])
	if !ok {
		return nil
	}
	day, err := strconv.Atoi(fields[1])
	if err != nil {
		return nil
	}
	h, mi, sec, ok := parseClock(fields[2])
	if !ok {
		return nil
	}
	year, inferred := 0, true
	if len(fields) >= 4 {
		if y, err := strconv.Atoi(fields[3]); err == nil && y >= 1601 && y <= 9999 {
			year, inferred = y, false
		}
	}
	if inferred {
		var okY bool
		year, okY = inferSyslogYear(mon, ctx)
		if !okY {
			return nil
		}
	}
	if !validYMD(year, int(mon), day) {
		return nil
	}
	t := time.Date(year, mon, day, h, mi, sec, 0, time.UTC)
	return []Candidate{newCand(r, t, loc, inferred)}
}

func parseKindWinUS(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	fields := strings.Fields(full)
	if len(fields) < 2 {
		return nil
	}
	cands := slashCandidates(r, fields[0], loc)
	h, mi, sec, ok := parseClock(fields[1])
	if !ok {
		return nil
	}
	ampm := ""
	if len(fields) > 2 {
		ampm = strings.ToUpper(fields[2])
	}
	h = applyAMPM(h, ampm)
	out := make([]Candidate, 0, len(cands))
	for _, c := range cands {
		t := c.Time
		c.Time = time.Date(t.Year(), t.Month(), t.Day(), h, mi, sec, 0, time.UTC)
		c.Precision = "second"
		c.RuleID = r.ID + "|" + c.RuleID
		out = append(out, c)
	}
	return out
}

func applyAMPM(h int, ampm string) int {
	switch ampm {
	case "PM":
		if h < 12 {
			return h + 12
		}
	case "AM":
		if h == 12 {
			return 0
		}
	}
	return h
}

func parseKindLongEN(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	return parseLongForm(r, full, loc, false)
}

func parseKindLongPT(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	return parseLongForm(r, full, loc, true)
}

func parseLongForm(r dateRule, full string, loc []int, pt bool) []Candidate {
	toks := strings.Fields(full)
	var month time.Month
	day, year := 0, 0
	for _, tok := range toks {
		clean := strings.Trim(tok, ",.")
		if strings.EqualFold(clean, "de") {
			continue
		}
		if m, ok := lookupMonth(clean); ok {
			month = m
			continue
		}
		clean = strings.TrimSuffix(clean, "st")
		clean = strings.TrimSuffix(clean, "nd")
		clean = strings.TrimSuffix(clean, "rd")
		clean = strings.TrimSuffix(clean, "th")
		n, err := strconv.Atoi(clean)
		if err != nil {
			continue
		}
		if n > 31 {
			year = n
			continue
		}
		if day == 0 {
			day = n
		}
	}
	if month == 0 || day == 0 || year == 0 || !validYMD(year, int(month), day) {
		return nil
	}
	_ = pt
	return []Candidate{newCand(r, time.Date(year, month, day, 0, 0, 0, 0, time.UTC), loc, false)}
}

func parseKindEpochS(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	n, err := strconv.ParseInt(full, 10, 64)
	if err != nil {
		return nil
	}
	t := time.Unix(n, 0).UTC()
	if !plausible(t) {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindEpochMs(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	n, err := strconv.ParseInt(full, 10, 64)
	if err != nil {
		return nil
	}
	t := time.Unix(n/1000, (n%1000)*int64(time.Millisecond)).UTC()
	if !plausible(t) {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindEpochUs(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	n, err := strconv.ParseInt(full, 10, 64)
	if err != nil {
		return nil
	}
	t := time.Unix(n/1000000, (n%1000000)*int64(time.Microsecond)).UTC()
	if !plausible(t) {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindEpochNs(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	n, err := strconv.ParseInt(full, 10, 64)
	if err != nil {
		return nil
	}
	t := time.Unix(0, n).UTC()
	if !plausible(t) {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindFiletime(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	n, err := strconv.ParseUint(full, 10, 64)
	if err != nil {
		return nil
	}
	t := FiletimeToTime(n)
	if !plausible(t) {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindWebkit(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	n, err := strconv.ParseUint(full, 10, 64)
	if err != nil {
		return nil
	}
	t := WebKitToTime(n)
	if !plausible(t) {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func parseKindFiletimeZero(r dateRule, _ string, loc []int, _ string, _ Context) []Candidate {
	return []Candidate{newCand(r, FiletimeToTime(0), loc, false)}
}

func parseKindFiletimePref(r dateRule, full string, loc []int, _ string, _ Context) []Candidate {
	d := digitsOf(full)
	if d == "0" {
		return []Candidate{newCand(r, FiletimeToTime(0), loc, false)}
	}
	n, err := strconv.ParseUint(d, 10, 64)
	if err != nil {
		return nil
	}
	t := FiletimeToTime(n)
	if !plausible(t) {
		return nil
	}
	return []Candidate{newCand(r, t, loc, false)}
}

func mergeOverlaps(cands []Candidate) []Candidate {
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].Priority != cands[j].Priority {
			return cands[i].Priority < cands[j].Priority
		}
		if cands[i].SpanStart != cands[j].SpanStart {
			return cands[i].SpanStart < cands[j].SpanStart
		}
		if cands[i].RuleID != cands[j].RuleID {
			return cands[i].RuleID < cands[j].RuleID
		}
		return cands[i].Time.Before(cands[j].Time)
	})
	var kept []Candidate
	for _, c := range cands {
		if spanTaken(kept, c) {
			continue
		}
		kept = append(kept, c)
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].SpanStart != kept[j].SpanStart {
			return kept[i].SpanStart < kept[j].SpanStart
		}
		if !kept[i].Time.Equal(kept[j].Time) {
			return kept[i].Time.Before(kept[j].Time)
		}
		return kept[i].RuleID < kept[j].RuleID
	})
	return kept
}

func spanTaken(kept []Candidate, c Candidate) bool {
	for _, k := range kept {
		if !spansOverlap(k, c) {
			continue
		}
		if sameAmbiguousPair(k, c) {
			continue
		}
		return true
	}
	return false
}

func spansOverlap(a, b Candidate) bool {
	return a.SpanStart < b.SpanEnd && b.SpanStart < a.SpanEnd
}

func sameAmbiguousPair(a, b Candidate) bool {
	return a.Ambiguous && b.Ambiguous && a.SpanStart == b.SpanStart && a.SpanEnd == b.SpanEnd
}

func resolveAmbiguity(cands []Candidate, ctx Context) []Candidate {
	switch ctx.DatePolicy {
	case "dmy":
		return keepSlashPolicy(cands, "date.slash.dmy")
	case "mdy":
		return keepSlashPolicy(cands, "date.slash.mdy")
	}
	dmy, mdy := siblingBias(cands)
	if dmy && !mdy {
		return keepSlashPolicy(cands, "date.slash.dmy")
	}
	if mdy && !dmy {
		return keepSlashPolicy(cands, "date.slash.mdy")
	}
	return cands
}

func siblingBias(cands []Candidate) (dmy, mdy bool) {
	for _, c := range cands {
		if c.Ambiguous {
			continue
		}
		if c.RuleID == "date.slash.dmy" {
			dmy = true
		}
		if c.RuleID == "date.slash.mdy" {
			mdy = true
		}
	}
	return dmy, mdy
}

func keepSlashPolicy(cands []Candidate, keepID string) []Candidate {
	out := make([]Candidate, 0, len(cands))
	for _, c := range cands {
		if !c.Ambiguous {
			out = append(out, c)
			continue
		}
		if c.RuleID != keepID {
			continue
		}
		c.Ambiguous = false
		out = append(out, c)
	}
	return out
}
