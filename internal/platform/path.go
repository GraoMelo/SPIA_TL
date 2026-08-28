package platform

import "strings"

func NormPath(p string) string {
	if p == "" {
		return ""
	}
	s := strings.ReplaceAll(p, `\`, "/")
	s = stripLongPathPrefix(s)
	s = collapseSlashes(s)
	return trimTrailingSlash(s)
}

func EqualPath(a, b string, caseSensitive bool) bool {
	na, nb := NormPath(a), NormPath(b)
	if caseSensitive {
		return na == nb
	}
	return strings.EqualFold(na, nb)
}

func stripLongPathPrefix(s string) string {
	upper := strings.ToUpper(s)
	if strings.HasPrefix(upper, "//?/UNC/") {
		return "//" + s[len("//?/UNC/"):]
	}
	if strings.HasPrefix(upper, "//./UNC/") {
		return "//" + s[len("//./UNC/"):]
	}
	if strings.HasPrefix(s, "//?/") {
		return s[len("//?/"):]
	}
	if strings.HasPrefix(s, "//./") {
		return s[len("//./"):]
	}
	return s
}

func collapseSlashes(s string) string {
	if s == "" {
		return s
	}
	unc := strings.HasPrefix(s, "//")
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	slash := false
	if unc {
		b.WriteString("//")
		i = 2
		slash = true
	}
	for ; i < len(s); i++ {
		if s[i] == '/' {
			if slash {
				continue
			}
			slash = true
			b.WriteByte('/')
			continue
		}
		slash = false
		b.WriteByte(s[i])
	}
	return b.String()
}

func trimTrailingSlash(s string) string {
	if s == "/" || isDriveRoot(s) {
		return s
	}
	if strings.HasPrefix(s, "//") {
		trimmed := strings.TrimRight(s, "/")
		if trimmed == "" {
			return "//"
		}
		return trimmed
	}
	return strings.TrimRight(s, "/")
}

func isDriveRoot(s string) bool {
	if len(s) != 3 || s[1] != ':' || s[2] != '/' {
		return false
	}
	return isDriveLetter(s[0])
}

func isDriveLetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func isDriveAbsWin(p string) bool {
	if len(p) < 3 || p[1] != ':' {
		return false
	}
	if p[2] != '\\' && p[2] != '/' {
		return false
	}
	return isDriveLetter(p[0])
}
