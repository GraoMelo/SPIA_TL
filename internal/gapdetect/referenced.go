package gapdetect

import (
	"context"

	"github.com/armorking/sepia/internal/evidence"
)

type referencedMissing struct{}

func (referencedMissing) ID() string { return KindReferencedMissing }

func (referencedMissing) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	var gaps []evidence.Gap
	for _, sub := range in.Assertions.Subjects() {
		if err := ctx.Err(); err != nil {
			return gaps, err
		}
		as := in.Assertions.For(sub)
		live := liveAssertions(as, in)
		if !matchesReferencedMissing(live, in.Collected) {
			continue
		}
		gaps = append(gaps, makeGap(KindReferencedMissing, sub, live, in))
	}
	return gaps, nil
}

func liveAssertions(as []Assertion, in Input) []Assertion {
	var live []Assertion
	for _, a := range as {
		if isNoisy(a, in) {
			continue
		}
		live = append(live, a)
	}
	return live
}

func matchesReferencedMissing(live []Assertion, c CollectedIndex) bool {
	if len(live) == 0 {
		return false
	}
	return !presentInCollection(live, c)
}

func presentInCollection(as []Assertion, c CollectedIndex) bool {
	for _, a := range as {
		if c.HasPath(a.Subject) {
			return true
		}
		if c.HasHash(a.Subject) {
			return true
		}
	}
	return false
}
