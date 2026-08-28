package ingest

import (
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

type Pipeline struct {
	Store    index.Store
	Embedder evidence.Embedder
	Clock    evidence.Clock
	Opts     Options
}

type Options struct {
	Roots                []string
	HotWorkers           int
	StructWorkers        int
	SlowWorkers          int
	EmbedBatch           int
	SlowItemBudget       time.Duration
	StatePath            string
	SkipSlowQueue        bool
	MaxFileSize          int64
	StateEvery           int
	CaseInsensitivePaths bool
}

type Progress struct {
	Documents int
	Chunks    int
	Path      string
	Queue     evidence.Queue
}

type Failure struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Deferred struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Summary struct {
	Documents      int                 `json:"documents"`
	Parsed         int                 `json:"parsed"`
	Chunks         int                 `json:"chunks"`
	Walked         int                 `json:"walked"`
	Failed         []Failure           `json:"failed"`
	Deferred       []Deferred          `json:"deferred"`
	DocDedupHits   int                 `json:"doc_dedup_hits"`
	EmbedDedupHits int                 `json:"embed_dedup_hits"`
	SymlinkLoops   []string            `json:"symlink_loops"`
	SourcePaths    map[string][]string `json:"source_paths"`
	ChunkIDs       []string            `json:"chunk_ids"`
}

type State struct {
	SavedAt string              `json:"saved_at"`
	Docs    map[string]DocState `json:"docs"`
}

type DocState struct {
	DocID       string   `json:"doc_id"`
	SourcePaths []string `json:"source_paths"`
	ChunkIDs    []string `json:"chunk_ids"`
}

type ParsedDoc struct {
	ParserID string
	Sections []Section
}

type Section struct {
	Title  string
	Page   int
	Kind   string
	Header string
	Blocks []Block
}

type Block struct {
	Text      string
	ByteStart int64
	ByteEnd   int64
}

type Chunker interface {
	Chunk(doc evidence.Document, parsed ParsedDoc) ([]evidence.Chunk, error)
}

type DefaultChunker struct{}

type fileEntry struct {
	AbsPath string
	RelPath string
	Root    string
	Queue   evidence.Queue
	Size    int64
	ModTime time.Time
}

type itemResult struct {
	entry    fileEntry
	doc      evidence.Document
	chunks   []evidence.Chunk
	err      error
	deferred bool
	reason   string
	parsed   bool
	dedupDoc bool
	skipped  bool
}
