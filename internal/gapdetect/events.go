package gapdetect

import (
	"context"
	"strings"

	"github.com/armorking/sepia/internal/evidence"
)

type SliceEvents []evidence.Event

func (s SliceEvents) Citing(ctx context.Context, subject string) ([]evidence.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if subject == "" {
		return nil, nil
	}
	var out []evidence.Event
	for _, e := range s {
		if eventCites(e, subject) {
			out = append(out, e)
		}
	}
	return out, nil
}

func eventCites(e evidence.Event, subject string) bool {
	if strings.Contains(e.Evidence, subject) || strings.Contains(e.Summary, subject) {
		return true
	}
	for _, ent := range e.Entities {
		if ent.Value == subject || ent.Norm == subject {
			return true
		}
	}
	return false
}

func attachEvents(ctx context.Context, g evidence.Gap, in Input) evidence.Gap {
	if in.Events == nil {
		return g
	}
	evs, err := in.Events.Citing(ctx, g.Subject)
	if err != nil || len(evs) == 0 {
		return g
	}
	g.FirstSeen, g.LastSeen = spanOf(nil, evs)
	return g
}
