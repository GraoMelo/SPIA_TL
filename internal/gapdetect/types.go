package gapdetect

import (
	"context"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

const (
	KindReferencedMissing = "referenced_missing"
	KindJournalOrphan     = "journal_orphan"
	KindSequenceGap       = "sequence_gap"
	KindTemporalHole      = "temporal_hole"
	KindHashMismatch      = "hash_mismatch"
	KindMassRename        = "mass_rename"
	KindEntropyShift      = "entropy_shift"
	KindLogCleared        = "log_cleared"
	KindRansomware        = "ransomware"
)

const (
	WeightS1 = 0.30
	WeightS2 = 0.20
	WeightS3 = 0.20
	WeightS4 = 0.10
	WeightS5 = 0.15
	WeightS6 = 0.05

	DefaultRansomwareThreshold = 0.60
	entropyLimit               = 7.9
	massRenameWindow           = 90 * time.Second
	massRenameMin              = 200
	unknownExtMin              = 20
	massMagicMin               = 5
	defaultTemporalHole        = 6 * time.Hour
)

type Detector interface {
	ID() string
	Detect(ctx context.Context, in Input) ([]evidence.Gap, error)
}

type EventReader interface {
	Citing(ctx context.Context, subject string) ([]evidence.Event, error)
}

type Input struct {
	Assertions          AssertionIndex
	Collected           CollectedIndex
	Events              EventReader
	Allowlist           Allowlist
	Clock               evidence.Clock
	Env                 map[string]string
	CaseSensitive       bool
	TemporalHoleMin     time.Duration
	RansomwareThreshold float64
	Manifest            []ManifestFile
	Journal             []JournalEntry
	Sequences           []SequencePoint
	Cadence             []CadencePoint
	Renames             []RenameEvent
	Entropy             []EntropySample
	Magic               []MagicSample
	Notes               []string
	ShadowOps           []ShadowEvent
	ClearLogs           []LogClearEvent
}

type Report struct {
	GeneratedAt time.Time           `json:"generated_at"`
	Gaps        []evidence.Gap      `json:"gaps"`
	Ransomware  []RansomwareFinding `json:"ransomware,omitempty"`
}

type RansomwareFinding struct {
	Subject     string    `json:"subject"`
	Score       float64   `json:"score"`
	Threshold   float64   `json:"threshold"`
	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`
	Volume      string    `json:"volume"`
	Signals     []string  `json:"signals"`
	Sample      []string  `json:"sample"`
}

type Witness struct {
	ID         string
	SourceKind string
}

type Allowlist struct {
	Prefixes []string
}

type PathOptions struct {
	Env           map[string]string
	CaseSensitive bool
}

type Assertion struct {
	Subject      string
	SubjectKind  string
	Original     string
	Witness      string
	When         time.Time
	Volume       string
	Host         string
	SourceKind   string
	ChunkID      string
	CodeRef      bool
	ExpectedHash string
}

type AssertionIndex struct {
	bySubject map[string][]Assertion
}

type CollectedFile struct {
	Path   string
	Hash   string
	Volume string
	Host   string
	DocID  string
}

type CollectedIndex struct {
	byPath     map[string]CollectedFile
	byHash     map[string]CollectedFile
	volumes    map[string]struct{}
	hosts      map[string]struct{}
	scopedVol  bool
	scopedHost bool
}

type ManifestFile struct {
	Path    string
	SHA256  string
	Witness string
	ChunkID string
	When    time.Time
}

type JournalEntry struct {
	Path    string
	Op      string
	When    time.Time
	Witness string
	ChunkID string
	Volume  string
	Host    string
}

type SequencePoint struct {
	Stream   string
	RecordID int64
	When     time.Time
	Witness  string
	ChunkID  string
}

type CadencePoint struct {
	Stream  string
	At      time.Time
	Cadence time.Duration
	Witness string
	ChunkID string
}

type RenameEvent struct {
	When    time.Time
	Path    string
	Old     string
	New     string
	NewExt  string
	Volume  string
	Witness string
	ChunkID string
}

type EntropySample struct {
	Path              string
	DeclaredExt       string
	Entropy           float64
	AlreadyCompressed bool
	Witness           string
	ChunkID           string
}

type MagicSample struct {
	Path    string
	Ext     string
	Magic   string
	Witness string
	ChunkID string
}

type LogClearEvent struct {
	Path      string
	When      time.Time
	Witness   string
	ChunkID   string
	Volume    string
	Host      string
	SourceKind string
}

type ShadowEvent struct {
	Kind    string
	When    time.Time
	Witness string
	ChunkID string
	Volume  string
}

type SignalSet struct {
	S1 bool
	S2 bool
	S3 bool
	S4 bool
	S5 bool
	S6 bool
}
