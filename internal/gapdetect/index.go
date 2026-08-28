package gapdetect

import (
	"sort"
	"strings"
)

func NewAssertionIndex(as []Assertion, opt PathOptions) AssertionIndex {
	m := make(map[string][]Assertion, len(as))
	for _, a := range as {
		if a.Original == "" {
			a.Original = a.Subject
		}
		a.Subject = NormalizeSubject(a, opt)
		m[a.Subject] = append(m[a.Subject], a)
	}
	return AssertionIndex{bySubject: m}
}

func (idx AssertionIndex) Subjects() []string {
	if len(idx.bySubject) == 0 {
		return nil
	}
	keys := make([]string, 0, len(idx.bySubject))
	for k := range idx.bySubject {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (idx AssertionIndex) For(subject string) []Assertion {
	return idx.bySubject[subject]
}

func NewCollectedIndex(files []CollectedFile, volumes, hosts []string) CollectedIndex {
	c := CollectedIndex{
		byPath:  make(map[string]CollectedFile, len(files)),
		byHash:  make(map[string]CollectedFile),
		volumes: make(map[string]struct{}),
		hosts:   make(map[string]struct{}),
	}
	for _, f := range files {
		c.byPath[f.Path] = f
		if f.Hash != "" {
			c.byHash[strings.ToLower(f.Hash)] = f
		}
	}
	for _, v := range volumes {
		if v == "" {
			continue
		}
		c.volumes[normVol(v)] = struct{}{}
		c.scopedVol = true
	}
	for _, h := range hosts {
		if h == "" {
			continue
		}
		c.hosts[strings.ToLower(h)] = struct{}{}
		c.scopedHost = true
	}
	return c
}

func (c CollectedIndex) HasPath(p string) bool {
	_, ok := c.byPath[p]
	return ok
}

func (c CollectedIndex) HasHash(h string) bool {
	_, ok := c.byHash[strings.ToLower(h)]
	return ok
}

func (c CollectedIndex) File(path string) (CollectedFile, bool) {
	f, ok := c.byPath[path]
	return f, ok
}

func (c CollectedIndex) VolumeCollected(v string) bool {
	if v == "" || !c.scopedVol {
		return true
	}
	_, ok := c.volumes[normVol(v)]
	return ok
}

func (c CollectedIndex) HostCollected(h string) bool {
	if h == "" || !c.scopedHost {
		return true
	}
	_, ok := c.hosts[strings.ToLower(h)]
	return ok
}

func normalizeCollected(c CollectedIndex, opt PathOptions) CollectedIndex {
	files := make([]CollectedFile, 0, len(c.byPath))
	for _, f := range c.byPath {
		f.Path = NormalizePath(f.Path, opt)
		f.Hash = strings.ToLower(f.Hash)
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	out := NewCollectedIndex(files, nil, nil)
	out.volumes = c.volumes
	out.hosts = c.hosts
	out.scopedVol = c.scopedVol
	out.scopedHost = c.scopedHost
	return out
}
