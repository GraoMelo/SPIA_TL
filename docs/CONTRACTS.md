# CONTRACTS.md — Interfaces e schemas congelados

Qualquer alteração aqui exige ADR e bump de `schema_version`. Os três arms **compartilham**
este arquivo; é o que torna o benchmark comparável.

## 1. Identificadores

| ID | Fórmula | Observação |
|---|---|---|
| `doc_id` | `sha256(bytes do arquivo)`, hex minúsculo | dedup de arquivo |
| `content_id` | `sha256(texto normalizado do chunk)` | dedup de embedding: não re-embedar |
| `chunk_id` | `<doc_id>:<page>:<ordinal>` com ordinal em 4 dígitos | ordenável lexicograficamente |
| `event_id` | `sha256(chunk_id + "|" + rule_id + "|" + event_type + "|" + date_start)` | idempotente |
| `gap_id` | `sha256(gap_kind + "|" + subject)` | `subject` é path/hash/URL normalizado |

Normalização de texto para `content_id`: NFC, CRLF→LF, colapso de espaços horizontais,
trim de linha, sem lowercase (case importa em hash e path).

## 2. Tipos Go (`internal/evidence`)

```go
type Document struct {
    DocID      string    `json:"doc_id"`
    SourcePath string    `json:"source_path"`   // relativo à raiz da coleta, com "/"
    SourceType string    `json:"source_type"`   // pdf, docx, evtx, csv, mbox, raw…
    Size       int64     `json:"size"`
    ModTime    time.Time `json:"mtime"`          // sempre UTC
    Queue      Queue     `json:"queue"`          // hot | structural | slow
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
    Kind        string `json:"kind"`          // rule | model | parser
    RuleID      string `json:"rule_id,omitempty"`
    ModelID     string `json:"model_id,omitempty"`
    ModelSHA256 string `json:"model_sha256,omitempty"`
    ChunkID     string `json:"chunk_id"`
}

type Event struct {
    EventID    string       `json:"event_id"`
    DocID      string       `json:"doc_id"`
    ChunkID    string       `json:"chunk_id"`
    DateStart  time.Time    `json:"event_date_start"`
    DateEnd    *time.Time   `json:"event_date_end"`
    Precision  string       `json:"date_precision"`  // year|month|day|hour|minute|second
    TZSource   string       `json:"tz_source"`       // explicit|assumed_utc|host_local
    EventType  string       `json:"event_type"`
    Entities   []Entity     `json:"entities"`
    Summary    string       `json:"event_summary"`   // extrativo, nunca gerado
    Evidence   string       `json:"evidence_text"`
    Confidence float64      `json:"confidence"`
    Provenance []Provenance `json:"provenance"`
}

type Gap struct {
    GapID      string       `json:"gap_id"`
    Kind       string       `json:"gap_kind"`     // ver tabela em T06
    Subject    string       `json:"subject"`
    FirstSeen  time.Time    `json:"first_seen"`
    LastSeen   time.Time    `json:"last_seen"`
    Witnesses  []string     `json:"witnesses"`    // fontes que afirmam a existência
    Absent     bool         `json:"absent_in_collection"`
    Confidence float64      `json:"confidence"`
    Provenance []Provenance `json:"provenance"`
}
```

## 3. Interfaces

```go
// Embedder — nunca implementado dentro de internal/ingest.
type Embedder interface {
    ModelID() string
    ModelSHA256() string
    Dim() int
    MaxBatch() int
    Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// Tagger — NER / token classification.
type Tagger interface {
    ModelID() string
    Tag(ctx context.Context, texts []string) ([][]Entity, error)
}

// Classifier — sequence classification / zero-shot.
type Classifier interface {
    ModelID() string
    Labels() []string
    Classify(ctx context.Context, texts []string) ([]Label, error)
}

// Store — o ponto de troca entre os três arms.
type Store interface {
    Open(ctx context.Context, cfg StoreConfig) error
    EnsureSchema(ctx context.Context, dim int) error
    BeginBulk(ctx context.Context) error          // arm pode desligar HNSW aqui
    UpsertChunks(ctx context.Context, chunks []Chunk, vecs [][]float32) error
    EndBulk(ctx context.Context) error            // arm reconstrói o índice ANN aqui
    Search(ctx context.Context, q Query) ([]Hit, error)
    Stats(ctx context.Context) (Stats, error)
    Close() error
}

type Query struct {
    Text      string
    Vector    []float32
    Keywords  []string
    From, To  *time.Time
    Entities  []string
    SourceTypes []string
    TopK      int
    Mode      string // vector | keyword | hybrid
}

// Clock injetável — proibido time.Now() direto em código de evidência.
type Clock interface{ Now() time.Time }
```

## 4. Compatibilidade de bundle (Catfish / Needlefish)

Algoritmo: **`catfish-merkle-file-v2`**. Não alterar. Nova regra ⇒ novo identificador.

```text
leaf = SHA256(0x00 || canonical({path, size, sha256}))
node = SHA256(0x01 || left || right)
```

- Folhas ordenadas por `path` (ordem de bytes UTF-8, não locale).
- Níveis com número ímpar de nós duplicam o último nó.
- `canonical(...)`: JSON com chaves em ordem lexicográfica, sem espaços, sem escapes
  desnecessários, UTF-8, inteiros sem ponto flutuante.
- Cada prova (`--proofs`) registra índice, folha e irmãos **com orientação**.
- Assinatura: Ed25519 sobre os **bytes exatos** de `manifest.json` — não sobre uma
  reserialização. O identificador da chave é o SHA-256 da chave pública Ed25519 crua.
- Árvore vazia (T01, congelado): `Root([]) = SHA256("")` =
  `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`.

## 5. Transporte visual (herdado do Catfish)

- Frames legados: JSON `CATFISH-VISUAL-V1`. Frames novos: `CATFISH-VISUAL-V2` com header
  binário fixo (sessão, índice, total, tamanho, hashes) + payload binário, encapsulado em
  Base64 sem JSON para preservar bytes entre leitores QR.
- QRs de dados usam ECC Low por padrão, `--ecc high` para capturas ruins; o QR de configuração
  sempre usa High.
- Decodificação: caminho rápido (hybrid binarizer) e, em falha, hybrid/global com `TRY_HARDER`,
  `PURE_BARCODE`, `ALSO_INVERTED` sobre a imagem original e ampliações 1x/2x/3x, em paralelo
  (`--workers`).
- SEPIA-TL **consome** esse transporte; não o modifica.

## 6. Extração — invariantes de segurança

Verificar todos os hashes, root Merkle e assinatura **antes** de criar qualquer arquivo.
Escrever em staging, publicar só após validação. Rejeitar paths absolutos, volumes, `..`,
links e tipos TAR não suportados. Essas invariantes valem também para qualquer índice ou
cache que o SEPIA-TL materialize a partir de um bundle.
