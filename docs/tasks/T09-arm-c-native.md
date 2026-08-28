# T09 — ARM C: braço de controle, 100% Go, CGO-free

| Campo | Valor |
|---|---|
| Fase | 4 |
| Branch | `arm/c-native` |
| Paralelizável | sim (com T07, T08) |
| Agente | builder |
| Depende de | T04, T05, T06 |
| Bloqueia | T10 |

## Hipótese sob teste

**BM25 + regras determinísticas entregam a maior parte do valor.** Este arm existe para tentar
provar que os arms A e B são desnecessários no seu corpus. Se ele perder, você ganha a
justificativa medida para pagar a complexidade. Se ele ganhar, você economizou um serviço, um
sidecar e uma dependência de ML no caminho crítico.

Um braço de controle que ninguém torce para vencer não é controle, é teatro. Implemente este
arm com o mesmo cuidado dos outros.

## Stack

| Camada | Escolha | Motivo |
|---|---|---|
| Armazenamento | SQLite via `modernc.org/sqlite` | Go puro, sem CGO, mesmo binário em Windows e WSL |
| Full-text | FTS5 com tokenizer unicode61 + `remove_diacritics 2` | BM25 nativo |
| Vetorial | shards `float32` mmap + varredura SIMD-friendly em Go | sem dependência externa |
| Timeline | mesmas tabelas SQLite | uma transação, uma consistência |

## Especificação

### 1. Esquema

```sql
CREATE TABLE chunks(
  chunk_id TEXT PRIMARY KEY, doc_id TEXT NOT NULL, content_id TEXT NOT NULL,
  page INTEGER, ordinal INTEGER, section TEXT,
  byte_start INTEGER, byte_end INTEGER, vec_row INTEGER
);
CREATE VIRTUAL TABLE chunks_fts USING fts5(text, content='', tokenize='unicode61 remove_diacritics 2');
CREATE TABLE vec_shards(shard_id INTEGER PRIMARY KEY, path TEXT, count INTEGER, dim INTEGER);
CREATE INDEX idx_chunks_doc ON chunks(doc_id);
CREATE INDEX idx_chunks_content ON chunks(content_id);
```

Pragmas obrigatórios: `journal_mode=WAL`, `synchronous=NORMAL` durante bulk e `FULL` depois,
`temp_store=MEMORY`, `mmap_size` calibrado, `cache_size` negativo em KiB.

### 2. Busca vetorial honesta

Varredura completa com produto interno sobre vetores normalizados, em shards de ~256 MiB
mapeados por `mmap`. Paralelismo por shard, top-K por heap. Sem HNSW.

Isso é O(n) — e a questão empírica é **onde** isso deixa de ser aceitável. Meça o ponto de
quebra e reporte: até 200k chunks, a varredura costuma ficar abaixo de 50 ms em CPU moderna com
vetores de 384 dims; a partir de 2M, não fica. O número real do seu hardware é o entregável,
não a expectativa.

Otimizações permitidas, nesta ordem: (1) truncar dimensão (Matryoshka de T03), (2) quantizar
para `int8` com escala por vetor e refinar top-100 em float32, (3) pré-filtrar por data ou
`source_type` antes da varredura — filtro de 5% do corpus torna O(n) irrelevante e é o caso
mais comum em investigação. Se (3) resolver, você não precisava de ANN.

### 3. Híbrido

BM25 do FTS5 + varredura vetorial, fundidos com o **mesmo** `fuseRRF` do arm A. Uma única
implementação de fusão, compartilhada, senão a comparação não vale.

### 4. Bulk

Transação única a cada 10k chunks, `INSERT` preparado, `chunks_fts` alimentado em lote,
shards vetoriais escritos sequencialmente com `bufio.Writer` de 4 MiB. Nada de `INSERT` por
linha com autocommit — é a diferença entre 200 e 20.000 linhas/s.

### 5. Portabilidade

Este é o único arm que produz **um binário e nada mais**. Teste explícito: copiar o `.exe` e o
diretório do caso para uma máquina limpa sem Docker, sem Rust, sem Python, e obter resposta.
Esse teste é o argumento inteiro do arm C — automatize-o.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestSchemaMigrationIdempotent` | rodar 3× |
| `TestBulkInsertTransactionBoundary` | 25k chunks, contagem final |
| `TestFTS5DiacriticsInsensitive` | "sessão" acha "sessao" |
| `TestFTS5ExactTokenCVE` | `CVE-2026-1234` não é quebrado pelo tokenizer |
| `TestVectorScanTopK` | contra referência força-bruta em Go |
| `TestVectorScanShardBoundary` | K maior que o shard |
| `TestInt8QuantizationRecall` | recall@10 do refino vs float32 puro |
| `TestPrefilterReducesScan` | filtro de data corta candidatos |
| `TestFuseRRFSharedWithArmA` | mesma função, mesmo resultado |
| `TestWALRecoveryAfterKill` | matar no meio da transação |
| `TestNoCGO` | `go build` com `CGO_ENABLED=0` no teste de build |

## DoD

- [ ] `CGO_ENABLED=0 go build` funciona em `windows/amd64` e `linux/amd64`
- [ ] Cobertura de `internal/index/native` ≥ 85% (é Go puro, não há desculpa)
- [ ] CRAP máximo ≤ 32
- [ ] Ponto de quebra da varredura O(n) medido e registrado
- [ ] Teste de "máquina limpa" automatizado em `scripts/clean-machine-test.{sh,ps1}`
