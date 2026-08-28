package gapdetect

import "strings"

func isNoisy(a Assertion, in Input) bool {
	if matchesAllowlist(a.Subject, in.Allowlist) {
		return true
	}
	if matchesUncollectedVolume(a.Volume, in.Collected) {
		return true
	}
	if matchesUncollectedHost(a.Host, in.Collected) {
		return true
	}
	if matchesTempFile(a.Subject) {
		return true
	}
	return matchesCodeRef(a)
}

func matchesAllowlist(path string, a Allowlist) bool {
	for _, p := range a.Prefixes {
		n := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), `\`, `/`))
		n = strings.TrimRight(n, "/")
		if n == "" {
			continue
		}
		if path == n || strings.HasPrefix(path, n+"/") {
			return true
		}
	}
	return false
}

func matchesUncollectedVolume(v string, c CollectedIndex) bool {
	return !c.VolumeCollected(v)
}

func matchesUncollectedHost(h string, c CollectedIndex) bool {
	return !c.HostCollected(h)
}

func matchesTempFile(path string) bool {
	b := baseName(path)
	bl := strings.ToLower(b)
	if strings.HasPrefix(b, "~$") || strings.HasPrefix(bl, "~$") {
		return true
	}
	if strings.HasSuffix(bl, ".tmp") {
		return true
	}
	return bl == "thumbs.db"
}

func matchesCodeRef(a Assertion) bool {
	if a.CodeRef {
		return true
	}
	k := strings.ToLower(a.SourceKind)
	return k == "code" || k == "documentation" || k == "docstring"
}
