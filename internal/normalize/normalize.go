package normalize

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/parser"
)

type Context struct{ OperationID, BundleID, HostID string }

func Event(ctx context.Context, meta Context, raw parser.RawEvent) (domain.EventRecord, error) {
	if err := ctx.Err(); err != nil {
		return domain.EventRecord{}, err
	}
	verification := raw.VerificationState
	if verification == "" {
		verification = "unverified"
	}
	e := domain.EventRecord{SchemaVersion: domain.EventSchemaVersion, OperationID: meta.OperationID, BundleID: meta.BundleID, HostID: meta.HostID, TimestampUTC: raw.Timestamp, TimestampOriginal: raw.TimestampOriginal, TimezoneOriginal: raw.TimezoneOriginal, TimestampType: raw.TimestampType, TimestampPrecision: raw.TimestampPrecision, ArtifactType: raw.ArtifactType, EventType: raw.EventType, Action: raw.Action, Outcome: raw.Outcome, Severity: raw.Severity, User: raw.User, Process: raw.Process, CommandLine: raw.CommandLine, SourceIP: raw.SourceIP, DestinationIP: raw.DestinationIP, FilePath: raw.FilePath, Description: raw.Description, RawReference: domain.RawReference{ArtifactID: raw.ArtifactID, Line: raw.Line, Offset: raw.Offset}, SourceSHA256: raw.SourceSHA256, ParserID: raw.ParserID, ParserVersion: raw.ParserVersion, VerificationState: verification, Tags: append([]string(nil), raw.Tags...), Extensions: clone(raw.Extensions)}
	if e.TimestampUTC != nil {
		t := e.TimestampUTC.UTC()
		e.TimestampUTC = &t
		e.NormalizationState = "timestamp_utc_known"
		if e.ClockConfidence == 0 {
			e.ClockConfidence = 1
		}
	} else {
		e.NormalizationState = "timestamp_unknown"
	}
	e.EventID = stableID(meta.HostID, raw)
	return e, nil
}

func Stream(ctx context.Context, meta Context, in <-chan parser.RawEvent, emit func(domain.EventRecord) error) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case raw, ok := <-in:
			if !ok {
				return nil
			}
			e, err := Event(ctx, meta, raw)
			if err != nil {
				return err
			}
			if err := emit(e); err != nil {
				return err
			}
		}
	}
}

func stableID(host string, r parser.RawEvent) string {
	parts := []string{host, r.ArtifactID, r.SourceSHA256, r.ParserID, strconv.FormatInt(r.Line, 10), strconv.FormatInt(r.Offset, 10), r.TimestampOriginal, r.EventType, r.Action, r.User, r.CommandLine, r.FilePath, r.Description}
	s := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(s[:])
}

func clone(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
