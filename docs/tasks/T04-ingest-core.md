# T04 — Núcleo de ingestão: três filas, dedup e chunking estrutural

| Campo | Valor |
|---|---|
| Fase | 2 |
| Paralelizável | sim (com T03) |
| Agente | builder |
| Depende de | T00, T01 |
| Bloqueia | T05, T06, T07, T08, T09 |

## Objetivo

Uma ingestão determinística, retomável e rápida, independente de qual índice está por baixo.
Este pacote é o que os três arms compartilham; qualquer coisa específica de índice aqui é bug.

## Arquitetura

```text
walk → triagem por fila → hash SHA-256 → dedup por doc_id
     → parse (por fila) → chunk estrutural → content_id → dedup de embedding
     → embed em lote → Store.UpsertChunks
     → (assíncrono) extração de eventos [T05] e de referências [T06]
```

### Três filas, com orçamento próprio

| Fila | Formatos | Paralelismo padrão | Regra |
|---|---|---|---|
| `hot` | txt, md, json, csv, tsv, log, html, eml simples, evtx exportado | `NumCPU` | extração determinística, embed imediato |
| `structural` | docx, xlsx, pptx, pdf textual, mbox | `NumCPU/2` | preserva título, seção, página, tabela |
| `slow` | pdf escaneado, imagens, áudio, vídeo, arquivos corrompidos | 1–2 | OCR/ASR **nunca** bloqueiam as outras filas |

A fila `slow` roda em um pool separado com seu próprio contexto e limite de tempo por item.
Um PDF escaneado de 400 páginas não pode segurar a ingestão de 40 mil logs. Se o item de fila
lenta estourar o limite, ele é marcado `deferred`, não `failed`, e a coleta continua.

### Dedup em dois níveis

1. `doc_id` = SHA-256 do arquivo. Calculado **antes** do parse, em streaming, com buffer de
   1 MiB. Arquivo repetido não é reparseado; apenas ganha um `SourcePath` adicional.
2. `content_id` = SHA-256 do chunk normalizado. Chunk repetido (cabeçalho de log, boilerplate
   de rodapé, assinatura de e-mail) **não é reembedado**; o vetor existente é reaproveitado.

Meça e reporte a taxa de acerto dos dois caches. Em corpora DFIR reais, o nível 2 costuma
economizar mais que qualquer otimização de modelo.

### Chunking estrutural

```go
type Chunker interface {
    Chunk(doc Document, parsed ParsedDoc) ([]Chunk, error)
}
```

Regras:
- Cortar em fronteira de estrutura (título, seção, página, célula, linha de log, mensagem de
  e-mail), nunca em contagem cega de caracteres.
- Alvo de 200–400 tokens, teto duro de 512, com **overlap zero** por padrão. Overlap infla o
  índice e duplica evidência no laudo; se um teste de recall provar que overlap ajuda, ative por
  configuração, com número medido.
- Tabela vira um chunk por linha **mais** um chunk de cabeçalho + primeiras N linhas, para dar
  contexto ao embedding.
- Linha de log muito longa (> 8 KiB) é truncada com marcador explícito e `truncated: true`;
  nunca descartada em silêncio.
- Chunk vazio ou só espaço é descartado antes do `content_id`.

### Retomada

`ingest.State` persistido a cada N documentos em `state.json` com escrita atômica
(tmp + rename). Ao reiniciar, arquivos com `doc_id` já persistido são pulados. Teste
obrigatório: matar o processo no meio (simulado com `context.Cancel` em ponto arbitrário) e
provar que a segunda execução converge para o mesmo conjunto de chunks — mesmo número, mesmos IDs.

## Interfaces

```go
type Pipeline struct {
    Store    index.Store
    Embedder evidence.Embedder
    Clock    evidence.Clock
    Opts     Options
}

type Options struct {
    Roots          []string
    HotWorkers     int
    StructWorkers  int
    SlowWorkers    int
    EmbedBatch     int
    SlowItemBudget time.Duration
    StatePath      string
    SkipSlowQueue  bool
    MaxFileSize    int64   // 0 = sem limite; acima disso, hash + metadados, sem parse
}

func (p *Pipeline) Run(ctx context.Context, progress func(Progress)) (Summary, error)
```

`Run` acumula erros em um único `err` e retorna no fim — o padrão já adotado em
`runParseAndNormalize`. Um arquivo ilegível não aborta a coleta; ele entra em
`Summary.Failed[]` com motivo.

## Portabilidade

- Todo path normalizado para `/` na fronteira de entrada, via uma única função `normPath`.
- Comparação de path **case-sensitive** por padrão; flag `--case-insensitive-paths` para volumes
  NTFS onde isso importe. Não adivinhe pelo SO: NTFS montado no WSL e ReFS se comportam diferente.
- Reparse points, junctions e symlinks: **não seguir** por padrão. Loop de symlink é vetor de DoS
  em coleta hostil. Detectar ciclo por `(dev, inode)` no Linux e por `FileID` no Windows.
- `\\?\` prefix para paths > 260 chars no Windows.
- Arquivo aberto/bloqueado no Windows: abrir com `FILE_SHARE_READ|WRITE|DELETE`; falhando,
  registrar `locked` e seguir.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestQueueRoutingTable` | tabela de extensão→fila, 40 casos |
| `TestDocIDDedupSkipsReparse` | mesmo arquivo em dois paths ⇒ 1 parse, 2 SourcePaths |
| `TestContentIDDedupSkipsEmbed` | chunk repetido ⇒ 1 chamada ao Embedder |
| `TestChunkerRespectsSectionBoundary` | doc sintético com 3 seções |
| `TestChunkerTableRowPerChunk` | CSV de 10 linhas ⇒ 11 chunks |
| `TestChunkerLongLineTruncated` | marcador e flag |
| `TestChunkerDropsEmpty` | linhas em branco |
| `TestSlowQueueDoesNotBlockHot` | fila lenta com item de 5s e `SlowItemBudget=1s` |
| `TestResumeConvergence` | cancelar em 10 pontos distintos, comparar conjunto final |
| `TestSymlinkLoopDetected` | ciclo A→B→A |
| `TestWindowsLongPath` | build tag windows |
| `TestErrorAccumulationSingleErr` | 3 arquivos ruins, 1 erro retornado, coleta completa |
| `TestDeterministicOrdering` | 5 execuções ⇒ mesma sequência de `chunk_id` |

Use o provider `deterministic` do `modelclient` em todos: zero rede, zero modelo.

## DoD

- [ ] `internal/ingest` com cobertura ≥ 85% (é o núcleo; 70% aqui é insuficiente)
- [ ] CRAP máximo do pacote ≤ 32; nenhuma função com CC > 25
- [ ] `go test -race ./internal/ingest/...` limpo
- [ ] Ingestão de `corpus-mini` idêntica em Windows e WSL: mesmo `chunk_id` set, mesmo count
- [ ] Taxa de dedup nível 1 e nível 2 reportada em `reports/tasks/T04.json`

## Armadilhas

- `filepath.Walk` é lento; use `filepath.WalkDir`. Em Windows, evite `os.Stat` por item quando
  `DirEntry.Info()` bastar.
- Goroutine por arquivo em corpus de 50k arquivos derruba o processo. Pool fixo, canal com buffer.
- `bufio.Scanner` estoura em linha > 64 KiB por padrão. Configure `Buffer` explicitamente ou use
  `bufio.Reader.ReadString`.
- Hash e parse na mesma passagem economizam I/O, mas acoplam falha de parse a falha de hash.
  Hash primeiro, sempre — hash é o que sustenta a cadeia de custódia.
