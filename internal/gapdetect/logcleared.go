package gapdetect

import (
	"context"

	"github.com/armorking/sepia/internal/evidence"
)

type logCleared struct{}

func (logCleared) ID() string { return KindLogCleared }

func (logCleared) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	var gaps []evidence.Gap
	seen := map[string]struct{}{}
	for _, e := range in.ClearLogs {
		if err := ctx.Err(); err != nil {
			return gaps, err
		}
		if e.Path == "" {
			continue
		}
		a := logClearAssertion(e)
		if isNoisy(a, in) {
			continue
		}
		if _, ok := seen[e.Path]; ok {
			continue
		}
		seen[e.Path] = struct{}{}
		gaps = append(gaps, makeGap(KindLogCleared, e.Path, []Assertion{a}, in))
	}
	return gaps, nil
}

func logClearAssertion(e LogClearEvent) Assertion {
	src := e.Witness
	if src == "" {
		src = "log-clear"
	}
	kind := e.SourceKind
	if kind == "" {
		kind = "evtx"
	}
	return Assertion{
		Subject:    e.Path,
		Original:   e.Path,
		Witness:    src,
		When:       e.When,
		Volume:     e.Volume,
		Host:       e.Host,
		SourceKind: kind,
		ChunkID:    e.ChunkID,
	}
}