package dateparse

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const filetimeUnixOffset int64 = 11644473600

func FiletimeToTime(ft uint64) time.Time {
	secs := int64(ft / 10000000)
	nsec := int64(ft%10000000) * 100
	return time.Unix(secs-filetimeUnixOffset, nsec).UTC()
}

func WebKitToTime(us uint64) time.Time {
	secs := int64(us / 1000000)
	nsec := int64(us%1000000) * 1000
	return time.Unix(secs-filetimeUnixOffset, nsec).UTC()
}

func plausible(t time.Time) bool {
	y := t.Year()
	return y >= 1601 && y <= 9999
}

func tzSource(policy string) string {
	switch policy {
	case "explicit":
		return "explicit"
	case "host_local":
		return "host_local"
	default:
		return "assumed_utc"
	}
}

func inferSyslogYear(month time.Month, ctx Context) (int, bool) {
	if y, ok := pickYear(ctx.neighborYears); ok {
		return wrapYear(y, month, ctx.FileModTime), true
	}
	if y, ok := yearFromName(ctx.FileName); ok {
		return wrapYear(y, month, ctx.FileModTime), true
	}
	if !ctx.FileModTime.IsZero() {
		return wrapYear(ctx.FileModTime.Year(), month, ctx.FileModTime), true
	}
	return 0, false
}

func pickYear(years []int) (int, bool) {
	if len(years) == 0 {
		return 0, false
	}
	cp := append([]int(nil), years...)
	sort.Ints(cp)
	return cp[len(cp)/2], true
}

func yearFromName(name string) (int, bool) {
	best := 0
	found := false
	n := len(name)
	for i := 0; i+4 <= n; i++ {
		chunk := name[i : i+4]
		if !allDigits(chunk) {
			continue
		}
		if i > 0 && isDigitByte(name[i-1]) {
			continue
		}
		if i+4 < n && isDigitByte(name[i+4]) {
			continue
		}
		y, err := strconv.Atoi(chunk)
		if err != nil || y < 1990 || y > 2100 {
			continue
		}
		best = y
		found = true
	}
	return best, found
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isDigitByte(s[i]) {
			return false
		}
	}
	return true
}

func isDigitByte(b byte) bool {
	return b >= '0' && b <= '9'
}

func wrapYear(year int, month time.Month, mtime time.Time) int {
	if mtime.IsZero() {
		return year
	}
	if month >= time.November && mtime.Month() <= time.February && mtime.Year() == year {
		return year - 1
	}
	return year
}

func yearsFrom(cands []Candidate) []int {
	seen := map[int]struct{}{}
	var ys []int
	for _, c := range cands {
		y := c.Time.Year()
		if y < 1990 || y > 2100 {
			continue
		}
		if _, ok := seen[y]; ok {
			continue
		}
		seen[y] = struct{}{}
		ys = append(ys, y)
	}
	sort.Ints(ys)
	return ys
}

func validYMD(y, m, d int) bool {
	if m < 1 || m > 12 || d < 1 || d > 31 || y < 1601 || y > 9999 {
		return false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t.Year() == y && int(t.Month()) == m && t.Day() == d
}

func parseClock(s string) (h, m, sec int, ok bool) {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	sec = 0
	var err3 error
	if len(parts) == 3 {
		sec, err3 = strconv.Atoi(parts[2])
	}
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 || sec < 0 || sec > 59 {
		return 0, 0, 0, false
	}
	return h, m, sec, true
}

func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
