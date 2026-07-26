package domain

import "time"

const (
	EventSchemaVersion   = "sepia-event-v1"
	ReceiptSchemaVersion = "sepia-receipt-v1"
)

type IntegrityState string

const (
	IntegrityUnknown  IntegrityState = "unknown"
	IntegrityVerified IntegrityState = "verified"
	IntegrityPartial  IntegrityState = "partial_verified"
	IntegrityCorrupt  IntegrityState = "corrupted"
)

type TrustState string

const (
	TrustUnknown      TrustState = "unknown"
	TrustTOFUNew      TrustState = "tofu_new"
	TrustTOFUTrusted  TrustState = "tofu_trusted"
	TrustTOFUConflict TrustState = "tofu_conflict"
)

type JobState string

const (
	JobCreated           JobState = "CREATED"
	JobPreflight         JobState = "PREFLIGHT"
	JobValidating        JobState = "VALIDATING"
	JobInventory         JobState = "INVENTORY"
	JobParsing           JobState = "PARSING"
	JobNormalizing       JobState = "NORMALIZING"
	JobFiltering         JobState = "FILTERING"
	JobEncoding          JobState = "ENCODING"
	JobCorrelating       JobState = "CORRELATING"
	JobExporting         JobState = "EXPORTING"
	JobComplete          JobState = "COMPLETE"
	JobPaused            JobState = "PAUSED"
	JobCancelledSafe     JobState = "CANCELLED_SAFE"
	JobFailedRecoverable JobState = "FAILED_RECOVERABLE"
	JobFailedFatal       JobState = "FAILED_FATAL"
	JobQuarantined       JobState = "QUARANTINED"
)

type RawReference struct {
	ArtifactID string `json:"artifact_id"`
	Line       int64  `json:"line,omitempty"`
	Offset     int64  `json:"offset,omitempty"`
}

type EventRecord struct {
	SchemaVersion       string            `json:"schema_version"`
	EventID             string            `json:"event_id"`
	OperationID         string            `json:"operation_id"`
	BundleID            string            `json:"bundle_id"`
	HostID              string            `json:"host_id"`
	TimestampUTC        *time.Time         `json:"timestamp_utc"`
	TimestampOriginal   string            `json:"timestamp_original,omitempty"`
	TimezoneOriginal    string            `json:"timezone_original,omitempty"`
	NormalizationState  string            `json:"normalization_state"`
	TimestampType       string            `json:"timestamp_type,omitempty"`
	TimestampPrecision  string            `json:"timestamp_precision,omitempty"`
	ClockConfidence     float64           `json:"clock_confidence"`
	ArtifactType        string            `json:"artifact_type"`
	EventType           string            `json:"event_type"`
	Action              string            `json:"action,omitempty"`
	Outcome             string            `json:"outcome,omitempty"`
	Severity            string            `json:"severity,omitempty"`
	User                string            `json:"user,omitempty"`
	Process             string            `json:"process,omitempty"`
	ParentProcess       string            `json:"parent_process,omitempty"`
	CommandLine         string            `json:"command_line,omitempty"`
	SourceIP            string            `json:"source_ip,omitempty"`
	DestinationIP       string            `json:"destination_ip,omitempty"`
	FilePath            string            `json:"file_path,omitempty"`
	Description         string            `json:"description"`
	RawReference        RawReference      `json:"raw_reference"`
	SourceSHA256        string            `json:"source_sha256"`
	ParserID            string            `json:"parser_id"`
	ParserVersion       string            `json:"parser_version"`
	VerificationState   string            `json:"verification_state"`
	Tags                []string          `json:"tags,omitempty"`
	Extensions          map[string]string `json:"extensions,omitempty"`
}

type ArtifactRecord struct {
	ArtifactID       string            `json:"artifact_id"`
	BundleID         string            `json:"bundle_id"`
	HostID           string            `json:"host_id"`
	Family           string            `json:"family"`
	OriginalPath     string            `json:"original_path"`
	TargetPath       string            `json:"target_path,omitempty"`
	ObjectID         string            `json:"object_id,omitempty"`
	MediaType        string            `json:"media_type,omitempty"`
	Size             int64             `json:"size,omitempty"`
	SHA256           string            `json:"sha256,omitempty"`
	Status           string            `json:"status"`
	VerificationState string           `json:"verification_state"`
	ParserCandidates []string          `json:"parser_candidates,omitempty"`
	Metadata         map[string]any    `json:"metadata,omitempty"`
}

type ReceiptRecord struct {
	SchemaVersion  string    `json:"schema_version"`
	ReceiptID      string    `json:"receipt_id"`
	JobID          string    `json:"job_id"`
	OperationID    string    `json:"operation_id"`
	HostID         string    `json:"host_id,omitempty"`
	Stage          string    `json:"stage"`
	Status         string    `json:"status"`
	InputHash      string    `json:"input_hash,omitempty"`
	OutputPath     string    `json:"output_path,omitempty"`
	OutputHash     string    `json:"output_hash,omitempty"`
	RecordsWritten int64     `json:"records_written"`
	CompletedAtUTC time.Time `json:"completed_at_utc"`
	SepiaVersion   string    `json:"sepia_version"`
	Warnings       []string  `json:"warnings,omitempty"`
}

type FilterDecision struct {
	EventID    string    `json:"event_id"`
	Selected   bool      `json:"selected"`
	Severity   string    `json:"severity,omitempty"`
	RuleIDs    []string  `json:"rule_ids,omitempty"`
	ReasonCodes []string `json:"reason_codes"`
	CreatedAt  time.Time `json:"created_at_utc"`
}

type EnrichmentRecord struct {
	EventID      string            `json:"event_id"`
	ModelID      string            `json:"model_id"`
	ModelSHA256  string            `json:"model_sha256"`
	InputSHA256  string            `json:"input_sha256"`
	Label        string            `json:"label,omitempty"`
	Confidence   float64           `json:"confidence,omitempty"`
	Entities     map[string]string `json:"entities,omitempty"`
	InferenceMS  float64           `json:"inference_ms,omitempty"`
	Status       string            `json:"status"`
}

type EpisodeRecord struct {
	EpisodeID         string    `json:"episode_id"`
	Title             string    `json:"title"`
	FirstSeen         time.Time `json:"first_seen"`
	LastSeen          time.Time `json:"last_seen"`
	Hosts             []string  `json:"hosts"`
	Users             []string  `json:"users,omitempty"`
	EventIDs          []string  `json:"event_ids"`
	DeterministicScore float64  `json:"deterministic_score"`
	SemanticScore     float64   `json:"semantic_score,omitempty"`
	Rules             []string  `json:"rules,omitempty"`
}

type InsightRecord struct {
	InsightID       string    `json:"insight_id"`
	Title           string    `json:"title"`
	Severity        string    `json:"severity"`
	Confidence      float64   `json:"confidence"`
	Status          string    `json:"status"`
	EpisodeIDs      []string  `json:"episode_ids,omitempty"`
	SupportingEvents []string `json:"supporting_events"`
	Reason          string    `json:"reason"`
	RuleIDs         []string  `json:"rule_ids,omitempty"`
	CreatedAt       time.Time `json:"created_at_utc"`
}
