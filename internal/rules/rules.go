package rules

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

const (
	RuleRootRemote          = "linux.root_remote_login"
	RuleDownloadTmp         = "linux.download_to_tmp"
	RuleCron                = "linux.cron_persistence"
	RuleCleanup             = "linux.cleanup_activity"
	RuleCreateExecuteDelete = "linux.create_execute_delete"
)

var reasons = map[string]string{RuleRootRemote: "ROOT_REMOTE_LOGIN", RuleDownloadTmp: "DOWNLOAD_TO_TEMP", RuleCron: "CRON_MODIFICATION", RuleCleanup: "ANTI_FORENSIC_CLEANUP", RuleCreateExecuteDelete: "CREATE_EXECUTE_DELETE_SEQUENCE"}

// ruleMatcher captures a single per-event rule and its predicate. Each rule
// owns its own condition set, keeping Evaluate as a flat dispatcher.
type ruleMatcher struct {
	name  string
	match func(e domain.EventRecord, lower string) bool
}

var eventRuleMatchers = []ruleMatcher{
	{name: RuleRootRemote, match: matchesRootRemote},
	{name: RuleDownloadTmp, match: matchesDownloadTmp},
	{name: RuleCron, match: matchesCron},
	{name: RuleCleanup, match: matchesCleanup},
}

func matchesRootRemote(e domain.EventRecord, _ string) bool {
	return e.EventType == "authentication" && e.Action == "login" && e.Outcome == "success" && e.User == "root" && e.SourceIP != ""
}

func matchesDownloadTmp(e domain.EventRecord, lower string) bool {
	downloader := strings.Contains(lower, "curl ") || strings.Contains(lower, "wget ")
	if !downloader && e.Action != "download" {
		return false
	}
	return strings.Contains(lower, "/tmp/") || strings.HasSuffix(lower, "/tmp")
}

func matchesCron(e domain.EventRecord, lower string) bool {
	if strings.Contains(lower, "crontab ") {
		return true
	}
	cronWrite := e.Action == "create" || e.Action == "modify" || e.Action == "write" || e.Action == "definition"
	if !cronWrite {
		return false
	}
	return strings.Contains(lower, "/etc/cron") || strings.Contains(strings.ToLower(e.Process), "cron")
}

func matchesCleanup(e domain.EventRecord, lower string) bool {
	if e.Action == "log_clear" {
		return true
	}
	return strings.Contains(lower, "history -c") || strings.Contains(lower, "shred ") || strings.Contains(lower, "rm -rf") || strings.Contains(lower, "> /var/log")
}

func Evaluate(ctx context.Context, events []domain.EventRecord) ([]domain.FilterDecision, error) {
	byID := make(map[string]*domain.FilterDecision)
	add := func(e domain.EventRecord, rule string) {
		d := byID[e.EventID]
		if d == nil {
			created := time.Time{}
			if e.TimestampUTC != nil {
				created = *e.TimestampUTC
			}
			d = &domain.FilterDecision{EventID: e.EventID, Selected: true, Severity: "medium", CreatedAt: created}
			byID[e.EventID] = d
		}
		d.RuleIDs = appendUnique(d.RuleIDs, rule)
		d.ReasonCodes = appendUnique(d.ReasonCodes, reasons[rule])
		if rule == RuleRootRemote || rule == RuleCreateExecuteDelete {
			d.Severity = "high"
		}
	}
	for _, e := range events {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lower := strings.ToLower(strings.Join([]string{e.Description, e.CommandLine, e.FilePath, e.Process}, " "))
		for _, matcher := range eventRuleMatchers {
			if matcher.match(e, lower) {
				add(e, matcher.name)
			}
		}
	}
	// Sequence correlation is deliberately strict: same host, same non-empty path,
	// ordered timestamps, and a ten minute window.
	type state struct{ create, execute *domain.EventRecord }
	states := map[string]state{}
	ordered := append([]domain.EventRecord(nil), events...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].TimestampUTC == nil {
			return false
		}
		if ordered[j].TimestampUTC == nil {
			return true
		}
		return ordered[i].TimestampUTC.Before(*ordered[j].TimestampUTC)
	})
	for i := range ordered {
		e := &ordered[i]
		if e.TimestampUTC == nil || e.FilePath == "" {
			continue
		}
		key := e.HostID + "\x00" + e.FilePath
		s := states[key]
		switch e.Action {
		case "create":
			s = state{create: e}
		case "execute":
			if s.create != nil && e.TimestampUTC.Sub(*s.create.TimestampUTC) <= 10*time.Minute {
				s.execute = e
			}
		case "delete":
			if s.create != nil && s.execute != nil && e.TimestampUTC.Sub(*s.create.TimestampUTC) <= 10*time.Minute {
				add(*s.create, RuleCreateExecuteDelete)
				add(*s.execute, RuleCreateExecuteDelete)
				add(*e, RuleCreateExecuteDelete)
				s = state{}
			}
		}
		states[key] = s
	}
	out := make([]domain.FilterDecision, 0, len(byID))
	for _, d := range byID {
		sort.Strings(d.RuleIDs)
		sort.Strings(d.ReasonCodes)
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EventID < out[j].EventID })
	return out, nil
}

func appendUnique(in []string, value string) []string {
	for _, v := range in {
		if v == value {
			return in
		}
	}
	return append(in, value)
}
