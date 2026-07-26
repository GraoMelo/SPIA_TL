package bundle

import (
	"encoding/json"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/trust"
)

const ManifestSchemaVersion = "octopus-manifest-v1"

type ComponentState string

const (
	StateUnknown     ComponentState = "unknown"
	StateVerified    ComponentState = "verified"
	StatePartial     ComponentState = "partial"
	StateMissing     ComponentState = "missing"
	StateInvalid     ComponentState = "invalid"
	StateUntrusted   ComponentState = "untrusted"
	StateUnsupported ComponentState = "unsupported"
)

type ComponentValidation struct {
	State  ComponentState `json:"state"`
	Detail string         `json:"detail,omitempty"`
}

type CaseCollision struct {
	FoldedPath string   `json:"folded_path"`
	Paths      []string `json:"paths"`
}

type Result struct {
	Root           string                  `json:"root"`
	SHA256         string                  `json:"sha256"`
	Package        ComponentValidation     `json:"package"`
	Manifest       ComponentValidation     `json:"manifest"`
	Signature      ComponentValidation     `json:"signature"`
	Payload        ComponentValidation     `json:"payload"`
	Collection     ComponentValidation     `json:"collection"`
	Custody        ComponentValidation     `json:"custody"`
	Trust          domain.TrustState       `json:"trust"`
	CaseCollisions []CaseCollision         `json:"case_collisions,omitempty"`
	Metadata       map[string][]byte       `json:"-"`
	Inventory      []domain.ArtifactRecord `json:"-"`
	ArchiveEntries int64                   `json:"archive_entries"`
	PayloadFiles   int64                   `json:"payload_files"`
	PayloadBytes   int64                   `json:"payload_bytes"`
	ManifestInfo   ManifestSummary         `json:"manifest_info"`
}

type ManifestSummary struct {
	Version         string `json:"version"`
	Schema          string `json:"schema"`
	CaseID          string `json:"case_id"`
	BundleID        string `json:"bundle_id"`
	Profile         string `json:"profile"`
	Platform        string `json:"platform"`
	ToolName        string `json:"tool_name"`
	ToolVersion     string `json:"tool_version"`
	ArtifactsLogged int    `json:"artifacts_logged"`
}

type Options struct {
	ExpectedSHA256   string
	SidecarPath      string
	TrustStore       *trust.Store
	RequireSignature bool
}

// Manifest models Octopus Core v1 while intentionally allowing unknown JSON
// fields to support additive producer changes.
type Manifest struct {
	Version           string             `json:"version,omitempty"`
	SchemaVersion     string             `json:"schema_version"`
	Schema            string             `json:"schema,omitempty"`
	BundleID          string             `json:"bundle_id"`
	OctopusBundleID   string             `json:"octopus_bundle_id,omitempty"`
	CaseID            string             `json:"case_id,omitempty"`
	HostID            string             `json:"host_id,omitempty"`
	Profile           string             `json:"profile,omitempty"`
	Platform          string             `json:"platform,omitempty"`
	ToolName          string             `json:"tool_name,omitempty"`
	ToolVersion       string             `json:"tool_version,omitempty"`
	Producer          Producer           `json:"producer,omitempty"`
	Collection        Collection         `json:"collection,omitempty"`
	CollectionSummary CollectionSummary  `json:"collection_summary,omitempty"`
	ArtifactResults   []ManifestArtifact `json:"artifact_results,omitempty"`
	Artifacts         []ManifestArtifact `json:"artifacts,omitempty"`
	Payloads          []ManifestArtifact `json:"payloads,omitempty"`
	Files             []ManifestArtifact `json:"files,omitempty"`
	Custody           []CustodyEvent     `json:"custody,omitempty"`
}

type CollectionSummary struct {
	TaskCount       int   `json:"task_count"`
	SuccessCount    int   `json:"success_count"`
	PartialCount    int   `json:"partial_count"`
	ErrorCount      int   `json:"error_count"`
	BytesCollected  int64 `json:"bytes_collected"`
	ArtifactsLogged int   `json:"artifacts_logged"`
}

type Producer struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type Collection struct {
	Status    string             `json:"status,omitempty"`
	Artifacts []ManifestArtifact `json:"artifacts,omitempty"`
	Payloads  []ManifestArtifact `json:"payloads,omitempty"`
}

type CustodyEvent struct {
	Action string `json:"action,omitempty"`
	Actor  string `json:"actor,omitempty"`
	At     string `json:"at,omitempty"`
}

type ManifestArtifact struct {
	ArtifactID   string         `json:"artifact_id,omitempty"`
	HostID       string         `json:"host_id,omitempty"`
	Family       string         `json:"family,omitempty"`
	OriginalPath string         `json:"original_path,omitempty"`
	SourcePath   string         `json:"source_path,omitempty"`
	Path         string         `json:"path,omitempty"`
	BundlePath   string         `json:"bundle_path,omitempty"`
	TargetPath   string         `json:"target_path,omitempty"`
	DstPath      string         `json:"dst_path,omitempty"`
	ArchivePath  string         `json:"archive_path,omitempty"`
	RelativePath string         `json:"relative_path,omitempty"`
	StoredPath   string         `json:"stored_path,omitempty"`
	MediaType    string         `json:"media_type,omitempty"`
	Size         int64          `json:"size,omitempty"`
	BytesWritten int64          `json:"bytes_written,omitempty"`
	SHA256       string         `json:"sha256,omitempty"`
	Status       string         `json:"status,omitempty"`
	Collected    *bool          `json:"collected,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
}

type SignatureMeta struct {
	SchemaVersion    string `json:"schema_version,omitempty"`
	Algorithm        string `json:"algorithm"`
	KeyID            string `json:"key_id"`
	PublicKey        string `json:"public_key"`
	Encoding         string `json:"encoding,omitempty"`
	Canonicalization string `json:"canonicalization,omitempty"`
	ManifestSHA256   string `json:"manifest_sha256,omitempty"`
}

type SignatureEnvelope struct {
	Algorithm string `json:"alg"`
	KeyID     string `json:"kid"`
	Signature string `json:"sig"`
}

func decodeManifest(data []byte) (Manifest, error) {
	var manifest Manifest
	err := json.Unmarshal(data, &manifest)
	return manifest, err
}

func (m Manifest) records() []ManifestArtifact {
	records := make([]ManifestArtifact, 0, len(m.ArtifactResults)+len(m.Artifacts)+len(m.Payloads)+len(m.Files)+len(m.Collection.Artifacts)+len(m.Collection.Payloads))
	records = append(records, m.ArtifactResults...)
	records = append(records, m.Artifacts...)
	records = append(records, m.Payloads...)
	records = append(records, m.Files...)
	records = append(records, m.Collection.Artifacts...)
	records = append(records, m.Collection.Payloads...)
	return records
}

func (a ManifestArtifact) payloadPath() string {
	for _, value := range []string{a.TargetPath, a.DstPath, a.BundlePath, a.ArchivePath, a.RelativePath, a.StoredPath, a.Path} {
		if value != "" {
			return value
		}
	}
	return ""
}

func (a ManifestArtifact) payloadSize() int64 {
	if a.BytesWritten != 0 {
		return a.BytesWritten
	}
	return a.Size
}

func (a ManifestArtifact) isCollected() bool {
	if a.Collected != nil {
		return *a.Collected
	}
	return a.Status == "" || a.Status == "collected" || a.Status == "COLLECTED"
}
