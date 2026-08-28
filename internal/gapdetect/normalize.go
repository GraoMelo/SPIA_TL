package gapdetect

import (
	"sort"
	"strings"
)

func NormalizePath(p string, opt PathOptions) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = stripExtendedPrefix(p)
	p = strings.ReplaceAll(p, `\`, `/`)
	p = expandEnv(p, opt.Env)
	p = collapseSlashes(p)
	p = strings.TrimRight(p, "/")
	if !opt.CaseSensitive {
		p = strings.ToLower(p)
	}
	return p
}

func NormalizeSubject(a Assertion, opt PathOptions) string {
	if strings.EqualFold(a.SubjectKind, "hash") {
		return strings.ToLower(strings.TrimSpace(a.Subject))
	}
	return NormalizePath(a.Subject, opt)
}

func stripExtendedPrefix(p string) string {
	if strings.HasPrefix(p, `\\?\UNC\`) {
		return `\\` + strings.TrimPrefix(p, `\\?\UNC\`)
	}
	if strings.HasPrefix(p, `\\?\`) {
		return strings.TrimPrefix(p, `\\?\`)
	}
	return p
}

func collapseSlashes(p string) string {
	unc := strings.HasPrefix(p, "//")
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	if unc {
		p = "/" + p
	}
	return p
}

type envPair struct {
	Name  string
	Value string
}

func expandEnv(p string, extra map[string]string) string {
	for _, e := range envList(extra) {
		if e.Name == "" {
			continue
		}
		p = strings.ReplaceAll(p, e.Name, strings.ReplaceAll(e.Value, `\`, `/`))
	}
	return p
}

func envList(extra map[string]string) []envPair {
	base := []envPair{
		{"%SystemRoot%", "C:/Windows"},
		{"%SYSTEMROOT%", "C:/Windows"},
		{"%WinDir%", "C:/Windows"},
		{"%WINDIR%", "C:/Windows"},
		{"%USERPROFILE%", "C:/Users/user"},
		{"%UserProfile%", "C:/Users/user"},
		{"%TEMP%", "C:/Windows/Temp"},
		{"%TMP%", "C:/Windows/Temp"},
	}
	if len(extra) == 0 {
		return base
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		base = append(base, envPair{k, extra[k]})
	}
	return base
}

func baseName(p string) string {
	p = strings.ReplaceAll(p, `\`, `/`)
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func extOf(name string) string {
	b := baseName(name)
	i := strings.LastIndex(b, ".")
	if i < 0 || i == len(b)-1 {
		return ""
	}
	return strings.ToLower(b[i:])
}

func normVol(v string) string {
	return strings.ToUpper(strings.TrimSpace(v))
}

func sortedKeys(m map[string]struct{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
