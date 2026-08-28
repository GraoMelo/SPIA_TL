package gapdetect

import (
	"context"
	"strings"

	"github.com/armorking/sepia/internal/evidence"
)

type hashMismatch struct{}

func (hashMismatch) ID() string { return KindHashMismatch }

func (hashMismatch) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	var gaps []evidence.Gap
	for _, m := range in.Manifest {
		if err := ctx.Err(); err != nil {
			return gaps, err
		}
		f, ok := in.Collected.File(m.Path)
		if !ok {
			continue
		}
		if strings.EqualFold(f.Hash, m.SHA256) {
			continue
		}
		as := []Assertion{{
			Subject:      m.Path,
			Witness:      m.Witness,
			When:         m.When,
			SourceKind:   "manifest",
			ChunkID:      m.ChunkID,
			ExpectedHash: m.SHA256,
		}}
		gaps = append(gaps, makeGap(KindHashMismatch, m.Path, as, in))
	}
	return gaps, nil
}
