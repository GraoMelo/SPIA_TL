// Package encoder provides an optional subprocess enrichment gateway.
package encoder

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/armorking/sepia/internal/adapter"
	"github.com/armorking/sepia/internal/domain"
)

type Fallback func(context.Context, []CanonicalEvent) ([]domain.EnrichmentRecord, error)

type Config struct {
	Runner          *adapter.Runner
	ModelID         string
	ModelSHA256     string
	BatchSize       int
	MaxRetries      int
	BreakerFailures int
	BreakerCooldown time.Duration
	Fallback        Fallback
	JobID           string
	OperationID     string
	SepiaVersion    string
}

type Gateway struct {
	config    Config
	mu        sync.Mutex
	failures  int
	openUntil time.Time
}

// CanonicalEvent intentionally excludes RawReference, SourceSHA256, metadata,
// extensions, and any artifact bytes. Its field order is the wire/hash order.
type CanonicalEvent struct {
	EventID       string   `json:"event_id"`
	HostID        string   `json:"host_id"`
	TimestampUTC  string   `json:"timestamp_utc,omitempty"`
	ArtifactType  string   `json:"artifact_type"`
	EventType     string   `json:"event_type"`
	Action        string   `json:"action,omitempty"`
	Outcome       string   `json:"outcome,omitempty"`
	Severity      string   `json:"severity,omitempty"`
	User          string   `json:"user,omitempty"`
	Process       string   `json:"process,omitempty"`
	ParentProcess string   `json:"parent_process,omitempty"`
	CommandLine   string   `json:"command_line,omitempty"`
	SourceIP      string   `json:"source_ip,omitempty"`
	DestinationIP string   `json:"destination_ip,omitempty"`
	FilePath      string   `json:"file_path,omitempty"`
	Description   string   `json:"description"`
	Tags          []string `json:"tags,omitempty"`
}

type batchRequest struct {
	Protocol    string           `json:"protocol"`
	ModelID     string           `json:"model_id"`
	ModelSHA256 string           `json:"model_sha256"`
	Events      []CanonicalEvent `json:"events"`
}

type batchResponse struct {
	Enrichments []domain.EnrichmentRecord `json:"enrichments"`
}

type Result struct {
	Enrichments []domain.EnrichmentRecord
	Receipts    []domain.ReceiptRecord
}

func New(config Config) (*Gateway, error) {
	if config.BatchSize <= 0 {
		return nil, errors.New("encoder batch size must be positive")
	}
	if config.MaxRetries < 0 || config.BreakerFailures < 1 || config.BreakerCooldown <= 0 {
		return nil, errors.New("invalid encoder retry or circuit breaker configuration")
	}
	if config.Runner != nil && (config.ModelID == "" || len(config.ModelSHA256) != 64) {
		return nil, errors.New("enabled encoder requires model ID and SHA-256")
	}
	return &Gateway{config: config}, nil
}

func (g *Gateway) Enrich(ctx context.Context, events []domain.EventRecord) (Result, error) {
	canonical := make([]CanonicalEvent, len(events))
	for i := range events {
		canonical[i] = canonicalize(events[i])
	}
	var result Result
	for start := 0; start < len(canonical); start += g.config.BatchSize {
		end := min(start+g.config.BatchSize, len(canonical))
		enrichments, receipt, err := g.enrichBatch(ctx, canonical[start:end])
		if err != nil {
			return result, err
		}
		result.Enrichments = append(result.Enrichments, enrichments...)
		result.Receipts = append(result.Receipts, receipt)
	}
	return result, nil
}

func (g *Gateway) enrichBatch(ctx context.Context, events []CanonicalEvent) ([]domain.EnrichmentRecord, domain.ReceiptRecord, error) {
	request := batchRequest{Protocol: "sepia-encoder-jsonl-v1", ModelID: g.config.ModelID, ModelSHA256: g.config.ModelSHA256, Events: events}
	requestJSON, _ := json.Marshal(request)
	inputHash := sum(requestJSON)
	var warnings []string
	if g.config.Runner != nil && g.allowAttempt() {
		var lastErr error
		for attempt := 0; attempt <= g.config.MaxRetries; attempt++ {
			output, err := g.config.Runner.Run(ctx, []any{request})
			if err == nil {
				var response batchResponse
				if len(output.Messages) != 1 {
					err = fmt.Errorf("encoder returned %d responses for one batch", len(output.Messages))
				} else if decodeErr := json.Unmarshal(output.Messages[0], &response); decodeErr != nil {
					err = fmt.Errorf("decode encoder response: %w", decodeErr)
				} else if validateErr := validateResponse(events, response.Enrichments, g.config); validateErr != nil {
					err = validateErr
				} else {
					g.recordSuccess()
					return response.Enrichments, g.receipt(inputHash, "enriched", int64(len(response.Enrichments)), warnings), nil
				}
			}
			lastErr = err
			if ctx.Err() != nil {
				return nil, domain.ReceiptRecord{}, ctx.Err()
			}
		}
		g.recordFailure()
		warnings = append(warnings, "encoder unavailable after bounded retries: "+lastErr.Error())
	} else if g.config.Runner == nil {
		warnings = append(warnings, "encoder subprocess disabled")
	} else {
		warnings = append(warnings, "encoder circuit breaker open")
	}

	fallback, err := g.fallback(ctx, events)
	if err != nil {
		return nil, domain.ReceiptRecord{}, fmt.Errorf("encoder fallback: %w", err)
	}
	return fallback, g.receipt(inputHash, "fallback", int64(len(fallback)), warnings), nil
}

func (g *Gateway) fallback(ctx context.Context, events []CanonicalEvent) ([]domain.EnrichmentRecord, error) {
	if g.config.Fallback != nil {
		return g.config.Fallback(ctx, events)
	}
	result := make([]domain.EnrichmentRecord, len(events))
	for i, event := range events {
		encoded, _ := json.Marshal(event)
		result[i] = domain.EnrichmentRecord{EventID: event.EventID, ModelID: "fallback", InputSHA256: sum(encoded), Status: "unavailable"}
	}
	return result, nil
}

func canonicalize(event domain.EventRecord) CanonicalEvent {
	result := CanonicalEvent{
		EventID: event.EventID, HostID: event.HostID, ArtifactType: event.ArtifactType,
		EventType: event.EventType, Action: event.Action, Outcome: event.Outcome,
		Severity: event.Severity, User: event.User, Process: event.Process,
		ParentProcess: event.ParentProcess, CommandLine: event.CommandLine,
		SourceIP: event.SourceIP, DestinationIP: event.DestinationIP, FilePath: event.FilePath,
		Description: event.Description, Tags: append([]string(nil), event.Tags...),
	}
	if event.TimestampUTC != nil {
		result.TimestampUTC = event.TimestampUTC.UTC().Format(time.RFC3339Nano)
	}
	sort.Strings(result.Tags)
	return result
}

func validateResponse(events []CanonicalEvent, records []domain.EnrichmentRecord, config Config) error {
	if len(records) != len(events) {
		return fmt.Errorf("encoder returned %d records for %d events", len(records), len(events))
	}
	for i := range records {
		if records[i].EventID != events[i].EventID {
			return fmt.Errorf("encoder response %d has unexpected event ID", i)
		}
		if records[i].ModelID != config.ModelID || records[i].ModelSHA256 != config.ModelSHA256 {
			return fmt.Errorf("encoder response %d has unexpected model identity", i)
		}
		encoded, _ := json.Marshal(events[i])
		if records[i].InputSHA256 != sum(encoded) {
			return fmt.Errorf("encoder response %d has unexpected input hash", i)
		}
	}
	return nil
}

func (g *Gateway) allowAttempt() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !time.Now().Before(g.openUntil)
}

func (g *Gateway) recordSuccess() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failures = 0
	g.openUntil = time.Time{}
}

func (g *Gateway) recordFailure() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failures++
	if g.failures >= g.config.BreakerFailures {
		g.openUntil = time.Now().Add(g.config.BreakerCooldown)
	}
}

func (g *Gateway) receipt(inputHash, status string, count int64, warnings []string) domain.ReceiptRecord {
	idSeed := inputHash + "\x00" + status
	return domain.ReceiptRecord{
		SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: sum([]byte(idSeed)),
		JobID: g.config.JobID, OperationID: g.config.OperationID, Stage: "enrichment",
		Status: status, InputHash: inputHash, RecordsWritten: count,
		CompletedAtUTC: time.Now().UTC(), SepiaVersion: g.config.SepiaVersion,
		Warnings: append([]string(nil), warnings...),
	}
}

func sum(value []byte) string {
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:])
}
