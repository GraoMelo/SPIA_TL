package dateparse

import "regexp"

type dateRule struct {
	ID        string
	Pattern   *regexp.Regexp
	Layout    string
	Precision string
	TZPolicy  string
	Priority  int
	Kind      string
}

type dateRuleSpec struct {
	ID, Pattern, Layout, Precision, TZPolicy, Kind string
	Priority                                       int
}

const (
	kindRFC3339      = "rfc3339"
	kindISOLocal     = "iso_local"
	kindISODate      = "iso_date"
	kindISOMonth     = "iso_month"
	kindBasicISO     = "iso_basic"
	kindSlash        = "slash"
	kindSyslog       = "syslog"
	kindWinUS        = "win_us"
	kindLongEN       = "long_en"
	kindLongPT       = "long_pt"
	kindEpochS       = "epoch_s"
	kindEpochMs      = "epoch_ms"
	kindEpochUs      = "epoch_us"
	kindEpochNs      = "epoch_ns"
	kindFiletime     = "filetime"
	kindWebkit       = "webkit"
	kindFiletimeZero = "filetime_zero"
	kindFiletimePref = "filetime_pref"
)

var dateRuleSpecs = []dateRuleSpec{
	{ID: "date.winevt.systemtime", Pattern: `SystemTime=["']([^"']+)["']`, Precision: "second", TZPolicy: "explicit", Kind: kindRFC3339, Priority: 8},
	{ID: "date.rfc3339", Pattern: `\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})`, Precision: "second", TZPolicy: "explicit", Kind: kindRFC3339, Priority: 10},
	{ID: "date.iso8601.offset", Pattern: `\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?[+-]\d{2}\d{2}`, Precision: "second", TZPolicy: "explicit", Kind: kindRFC3339, Priority: 11},
	{ID: "date.iso8601.basic", Pattern: `\d{8}T\d{6}(?:Z|[+-]\d{2}:?\d{2})`, Precision: "second", TZPolicy: "explicit", Kind: kindBasicISO, Priority: 12},
	{ID: "date.filetime.prefixed", Pattern: `(?i)\b(?:FILETIME|MFT|PREFETCH)[:\s]+\d{18}\b`, Precision: "second", TZPolicy: "assume_utc", Kind: kindFiletimePref, Priority: 13},
	{ID: "date.filetime.zero", Pattern: `(?i)\bFILETIME[:\s]+0\b`, Precision: "second", TZPolicy: "assume_utc", Kind: kindFiletimeZero, Priority: 14},
	{ID: "date.long.en.mdy", Pattern: `(?i)\b(?:January|February|March|April|May|June|July|August|September|October|November|December|Jan|Feb|Mar|Apr|Jun|Jul|Aug|Sep|Sept|Oct|Nov|Dec)\s+\d{1,2}(?:st|nd|rd|th)?,?\s+\d{4}\b`, Precision: "day", TZPolicy: "assume_utc", Kind: kindLongEN, Priority: 16},
	{ID: "date.long.en.dmy", Pattern: `(?i)\b\d{1,2}(?:st|nd|rd|th)?\s+(?:January|February|March|April|May|June|July|August|September|October|November|December|Jan|Feb|Mar|Apr|Jun|Jul|Aug|Sep|Sept|Oct|Nov|Dec)\s+\d{4}\b`, Precision: "day", TZPolicy: "assume_utc", Kind: kindLongEN, Priority: 16},
	{ID: "date.long.pt", Pattern: `(?i)\b\d{1,2}\s+de\s+(?:janeiro|fevereiro|março|marco|abril|maio|junho|julho|agosto|setembro|outubro|novembro|dezembro)\s+de\s+\d{4}\b`, Precision: "day", TZPolicy: "assume_utc", Kind: kindLongPT, Priority: 16},
	{ID: "date.iso8601.local", Pattern: `\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?`, Precision: "second", TZPolicy: "assume_utc", Kind: kindISOLocal, Priority: 20},
	{ID: "date.iso8601.hour", Pattern: `\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}`, Precision: "minute", TZPolicy: "assume_utc", Kind: kindISOLocal, Priority: 21},
	{ID: "date.syslog", Pattern: `(?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)\s+\d{1,2}\s+\d{2}:\d{2}:\d{2}(?:\s+\d{4})?`, Precision: "second", TZPolicy: "assume_utc", Kind: kindSyslog, Priority: 22},
	{ID: "date.winevt.us", Pattern: `\d{1,2}/\d{1,2}/\d{4}\s+\d{1,2}:\d{2}:\d{2}(?:\s*[AaPp][Mm])?`, Precision: "second", TZPolicy: "assume_utc", Kind: kindWinUS, Priority: 24},
	{ID: "date.iso8601.date", Pattern: `\d{4}-\d{2}-\d{2}`, Precision: "day", TZPolicy: "assume_utc", Kind: kindISODate, Priority: 30},
	{ID: "date.iso8601.month", Pattern: `\d{4}-\d{2}`, Precision: "month", TZPolicy: "assume_utc", Kind: kindISOMonth, Priority: 35},
	{ID: "date.slash", Pattern: `\b\d{1,2}[/.-]\d{1,2}[/.-]\d{4}\b`, Precision: "day", TZPolicy: "assume_utc", Kind: kindSlash, Priority: 40},
	{ID: "date.filetime", Pattern: `\b\d{18}\b`, Precision: "second", TZPolicy: "assume_utc", Kind: kindFiletime, Priority: 44},
	{ID: "date.webkit", Pattern: `\b\d{17}\b`, Precision: "second", TZPolicy: "assume_utc", Kind: kindWebkit, Priority: 44},
	{ID: "date.epoch.ns", Pattern: `\b\d{19}\b`, Precision: "second", TZPolicy: "explicit", Kind: kindEpochNs, Priority: 45},
	{ID: "date.epoch.us", Pattern: `\b\d{16}\b`, Precision: "second", TZPolicy: "explicit", Kind: kindEpochUs, Priority: 46},
	{ID: "date.epoch.ms", Pattern: `\b\d{13}\b`, Precision: "second", TZPolicy: "explicit", Kind: kindEpochMs, Priority: 47},
	{ID: "date.epoch.s", Pattern: `\b\d{10}\b`, Precision: "second", TZPolicy: "explicit", Kind: kindEpochS, Priority: 48},
}

var dateRules []dateRule

type parseFunc func(r dateRule, full string, loc []int, text string, ctx Context) []Candidate

var parsers map[string]parseFunc

func init() {
	dateRules = make([]dateRule, len(dateRuleSpecs))
	for i, s := range dateRuleSpecs {
		dateRules[i] = dateRule{
			ID:        s.ID,
			Pattern:   regexp.MustCompile(s.Pattern),
			Layout:    s.Layout,
			Precision: s.Precision,
			TZPolicy:  s.TZPolicy,
			Priority:  s.Priority,
			Kind:      s.Kind,
		}
	}
	parsers = map[string]parseFunc{
		kindRFC3339:      parseKindRFC3339,
		kindISOLocal:     parseKindISOLocal,
		kindISODate:      parseKindISODate,
		kindISOMonth:     parseKindISOMonth,
		kindBasicISO:     parseKindBasicISO,
		kindSlash:        parseKindSlash,
		kindSyslog:       parseKindSyslog,
		kindWinUS:        parseKindWinUS,
		kindLongEN:       parseKindLongEN,
		kindLongPT:       parseKindLongPT,
		kindEpochS:       parseKindEpochS,
		kindEpochMs:      parseKindEpochMs,
		kindEpochUs:      parseKindEpochUs,
		kindEpochNs:      parseKindEpochNs,
		kindFiletime:     parseKindFiletime,
		kindWebkit:       parseKindWebkit,
		kindFiletimeZero: parseKindFiletimeZero,
		kindFiletimePref: parseKindFiletimePref,
	}
}
