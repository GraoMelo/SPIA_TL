package gapdetect

import (
	"context"

	"github.com/armorking/sepia/internal/evidence"
)

type journalOrphan struct{}

func (journalOrphan) ID() string { return KindJournalOrphan }

func (journalOrphan) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	var gaps []evidence.Gap
	seen := map[string]struct{}{}
	for _, j := range in.Journal {
		if err := ctx.Err(); err != nil {
			return gaps, err
		}
		if j.Path == "" {
			continue
		}
		a := journalAssertion(j)
		if isNoisy(a, in) || in.Collected.HasPath(j.Path) {
			continue
		}
		if _, ok := seen[j.Path]; ok {
			continue
		}
		seen[j.Path] = struct{}{}
		gaps = append(gaps, makeGap(KindJournalOrphan, j.Path, []Assertion{a}, in))
	}
	return gaps, nil
}

func journalAssertion(j JournalEntry) Assertion {
	src := j.Witness
	if src == "" {
		src = "usn"
	}
	return Assertion{
		Subject:    j.Path,
		Original:   j.Path,
		Witness:    src,
		When:       j.When,
		Volume:     j.Volume,
		Host:       j.Host,
		SourceKind: "journal",
		ChunkID:    j.ChunkID,
	}
}
