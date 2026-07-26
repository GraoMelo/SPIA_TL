package insight

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func Build(ctx context.Context, episodes []domain.EpisodeRecord, now time.Time) ([]domain.InsightRecord, error) {
	out := make([]domain.InsightRecord, 0, len(episodes))
	for _, ep := range episodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		severity := "medium"
		for _, r := range ep.Rules {
			if strings.Contains(r, "root_remote") || strings.Contains(r, "create_execute_delete") {
				severity = "high"
				break
			}
		}
		support := append([]string(nil), ep.EventIDs...)
		sort.Strings(support)
		rules := append([]string(nil), ep.Rules...)
		sort.Strings(rules)
		sum := sha256.Sum256([]byte(ep.EpisodeID + "\x00" + strings.Join(support, "\x00")))
		out = append(out, domain.InsightRecord{InsightID: hex.EncodeToString(sum[:]), Title: "Activity requiring analyst review", Severity: severity, Confidence: ep.DeterministicScore, Status: "needs_analyst_review", EpisodeIDs: []string{ep.EpisodeID}, SupportingEvents: support, Reason: "Deterministic rules correlated related events without asserting a final conclusion.", RuleIDs: rules, CreatedAt: now.UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].InsightID < out[j].InsightID })
	return out, nil
}
