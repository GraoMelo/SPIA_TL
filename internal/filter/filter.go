package filter

import (
	"context"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

type Query struct {
	HostID, User, EventType, Action, Outcome, Severity, ArtifactType string
	Text                                                             string
	From, To                                                         *time.Time
	Tags                                                             []string
}

func Match(e domain.EventRecord, q Query) bool {
	pairs := [][2]string{{q.HostID, e.HostID}, {q.User, e.User}, {q.EventType, e.EventType}, {q.Action, e.Action}, {q.Outcome, e.Outcome}, {q.Severity, e.Severity}, {q.ArtifactType, e.ArtifactType}}
	for _, pair := range pairs {
		if pair[0] != "" && !strings.EqualFold(pair[0], pair[1]) {
			return false
		}
	}
	if q.From != nil && (e.TimestampUTC == nil || e.TimestampUTC.Before(*q.From)) {
		return false
	}
	if q.To != nil && (e.TimestampUTC == nil || e.TimestampUTC.After(*q.To)) {
		return false
	}
	text := strings.ToLower(strings.Join([]string{e.Description, e.CommandLine, e.FilePath, e.User, e.Process, e.SourceIP}, " "))
	if q.Text != "" && !strings.Contains(text, strings.ToLower(q.Text)) {
		return false
	}
	for _, wanted := range q.Tags {
		found := false
		for _, tag := range e.Tags {
			if strings.EqualFold(wanted, tag) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func Stream(ctx context.Context, in <-chan domain.EventRecord, q Query, emit func(domain.EventRecord) error) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e, ok := <-in:
			if !ok {
				return nil
			}
			if Match(e, q) {
				if err := emit(e); err != nil {
					return err
				}
			}
		}
	}
}
