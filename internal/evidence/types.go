package evidence

import "time"

type Queue string

const (
	QueueHot        Queue = "hot"
	QueueStructural Queue = "structural"
	QueueSlow       Queue = "slow"
)

type Document struct {
	DocID      string    `json:"doc_id"`
	SourcePath string    `json:"source_path"`
	SourceType string    `json:"source_type"`
	Size       int64     `json:"size"`
	ModTime    time.Time `json:"mtime"`
	Queue      Queue     `json:"queue"`
	ParserID   string    `json:"parser_id"`
}

type Chunk struct {
	ChunkID   string `json:"chunk_id"`
	DocID     string `json:"doc_id"`
	ContentID string `json:"content_id"`
	Ordinal   int    `json:"ordinal"`
	Page      int    `json:"page"`
	Section   string `json:"section"`
	ByteStart int64  `json:"byte_start"`
	ByteEnd   int64  `json:"byte_end"`
	Text      string `json:"text"`
}

type Provenance struct {
	Kind         string `json:"kind"`
	RuleID       string `json:"rule_id,omitempty"`
	ModelID      string `json:"model_id,omitempty"`
	ModelSHA256  string `json:"model_sha256,omitempty"`
	ChunkID      string `json:"chunk_id"`
	YearInferred bool   `json:"year_inferred,omitempty"`
}

type Entity struct {
	Type       string  `json:"type"`
	Value      string  `json:"value"`
	Norm       string  `json:"norm,omitempty"`
	Start      int     `json:"start,omitempty"`
	End        int     `json:"end,omitempty"`
	Confidence float64 `json:"confidence,omitempty"`
}

type Event struct {
	EventID    string       `json:"event_id"`
	DocID      string       `json:"doc_id"`
	ChunkID    string       `json:"chunk_id"`
	DateStart  time.Time    `json:"event_date_start"`
	DateEnd    *time.Time   `json:"event_date_end"`
	Precision  string       `json:"date_precision"`
	TZSource   string       `json:"tz_source"`
	EventType  string       `json:"event_type"`
	Entities   []Entity     `json:"entities"`
	Summary    string       `json:"event_summary"`
	Evidence   string       `json:"evidence_text"`
	Confidence float64      `json:"confidence"`
	Provenance []Provenance `json:"provenance"`
}

type Gap struct {
	GapID      string       `json:"gap_id"`
	Kind       string       `json:"gap_kind"`
	Subject    string       `json:"subject"`
	FirstSeen  time.Time    `json:"first_seen"`
	LastSeen   time.Time    `json:"last_seen"`
	Witnesses  []string     `json:"witnesses"`
	Absent     bool         `json:"absent_in_collection"`
	Confidence float64      `json:"confidence"`
	Provenance []Provenance `json:"provenance"`
}

type Label struct {
	Name       string  `json:"name"`
	Confidence float64 `json:"confidence"`
}
