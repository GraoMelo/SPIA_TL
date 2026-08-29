package gapdetect

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/armorking/sepia/internal/evidence"
)

func DefaultDetectors() []Detector {
	return sortedDetectors([]Detector{
		referencedMissing{},
		journalOrphan{},
		sequenceGap{},
		temporalHole{},
		hashMismatch{},
		massRename{},
		entropyShift{},
		logCleared{},
		ransomware{},
	})
}

func sortedDetectors(dets []Detector) []Detector {
	out := append([]Detector(nil), dets...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

func Run(ctx context.Context, in Input, detectors []Detector) (Report, error) {
	in = prepareInput(in)
	if detectors == nil {
		detectors = DefaultDetectors()
	} else {
		detectors = sortedDetectors(detectors)
	}
	var gaps []evidence.Gap
	var errs []error
	for _, d := range detectors {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		found, err := d.Detect(ctx, in)
		if err != nil {
			errs = append(errs, err)
		}
		for i := range found {
			gaps = append(gaps, attachEvents(ctx, found[i], in))
		}
	}
	sortGaps(gaps)
	rep := Report{Gaps: gaps}
	if in.Clock != nil {
		rep.GeneratedAt = in.Clock.Now()
	}
	rep.Ransomware = ransomwareFrom(gaps, in.RansomwareThreshold)
	return rep, joinErr(errs)
}

func prepareInput(in Input) Input {
	opt := PathOptions{Env: in.Env, CaseSensitive: in.CaseSensitive}
	in.Assertions = NewAssertionIndex(flattenAssertions(in.Assertions), opt)
	in.Collected = normalizeCollected(in.Collected, opt)
	in.Journal = normalizeJournal(in.Journal, opt)
	in.Manifest = normalizeManifest(in.Manifest, opt)
	in.Renames = normalizeRenames(in.Renames, opt)
	in.Entropy = normalizeEntropy(in.Entropy, opt)
	in.Magic = normalizeMagic(in.Magic, opt)
	if in.TemporalHoleMin == 0 {
		in.TemporalHoleMin = defaultTemporalHole
	}
	if in.RansomwareThreshold == 0 {
		in.RansomwareThreshold = DefaultRansomwareThreshold
	}
	return in
}

func flattenAssertions(idx AssertionIndex) []Assertion {
	subs := idx.Subjects()
	var out []Assertion
	for _, s := range subs {
		out = append(out, idx.For(s)...)
	}
	return out
}

func normalizeJournal(items []JournalEntry, opt PathOptions) []JournalEntry {
	out := make([]JournalEntry, len(items))
	for i, j := range items {
		j.Path = NormalizePath(j.Path, opt)
		out[i] = j
	}
	return out
}

func normalizeManifest(items []ManifestFile, opt PathOptions) []ManifestFile {
	out := make([]ManifestFile, len(items))
	for i, m := range items {
		m.Path = NormalizePath(m.Path, opt)
		m.SHA256 = strings.ToLower(m.SHA256)
		out[i] = m
	}
	return out
}

func normalizeRenames(items []RenameEvent, opt PathOptions) []RenameEvent {
	out := make([]RenameEvent, len(items))
	for i, r := range items {
		r.Path = NormalizePath(r.Path, opt)
		r.NewExt = strings.ToLower(r.NewExt)
		out[i] = r
	}
	return out
}

func normalizeEntropy(items []EntropySample, opt PathOptions) []EntropySample {
	out := make([]EntropySample, len(items))
	for i, e := range items {
		e.Path = NormalizePath(e.Path, opt)
		e.DeclaredExt = strings.ToLower(e.DeclaredExt)
		out[i] = e
	}
	return out
}

func normalizeMagic(items []MagicSample, opt PathOptions) []MagicSample {
	out := make([]MagicSample, len(items))
	for i, m := range items {
		m.Path = NormalizePath(m.Path, opt)
		m.Ext = strings.ToLower(m.Ext)
		out[i] = m
	}
	return out
}

func joinErr(errs []error) error {
	var out error
	for _, e := range errs {
		if e != nil {
			out = errors.Join(out, e)
		}
	}
	return out
}

func ransomwareFrom(gaps []evidence.Gap, threshold float64) []RansomwareFinding {
	var out []RansomwareFinding
	for _, g := range gaps {
		if g.Kind != KindRansomware {
			continue
		}
		out = append(out, RansomwareFinding{
			Subject:     g.Subject,
			Score:       g.Confidence,
			Threshold:   threshold,
			WindowStart: g.FirstSeen,
			WindowEnd:   g.LastSeen,
			Volume:      g.Subject,
			Signals:     g.Witnesses,
			Sample:      g.Witnesses,
		})
	}
	return out
}
