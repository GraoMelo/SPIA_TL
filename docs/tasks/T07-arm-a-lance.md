# T07 — ARM A: LanceDB embutido via sidecar `sepia-index`

| Campo | Valor |
|---|---|
| Fase | 4 |
| Branch | `arm/a-lance` |
| Paralelizável | sim (com T08, T09) |
| Agente | builder |
| Depende de | T04, T05, T06 |
| Bloqueia | T10 |

## Hipótese sob teste

Um banco vetorial embutido no filesystem, sem servidor para operar, entrega busca híbrida
suficiente com o menor custo operacional — e sobrevive a ser copiado junto com o bundle do caso.

## Por que sidecar e não binding Go

LanceDB não tem SDK Go de primeira classe. As opções honestas são: (a) escrever binding CGO
sobre a lib Rust — viola a diretiva CGO-free e quebra o build Windows, (b) sidecar de processo
com contrato gRPC. Escolhemos (b). Se durante a implementação aparecer um binding Go maduro,
isso é achado de benchmark e vira ADR — não uma troca silenciosa.

## Entregáveis

```text
sidecar/sepia-index/            # Rust ou Python, gRPC, proto versionado
  proto/index.proto
  src/…
internal/index/lance/
  store.go        # implementa index.Store
  client.go       # cliente gRPC gerado
  config.go
  *_test.go
scripts/sidecar-lance.{sh,ps1} # sobe/derruba o sidecar
```

## Especificação

### 1. `proto/index.proto`

```proto
service Index {
  rpc EnsureSchema(EnsureSchemaRequest) returns (Empty);
  rpc BeginBulk(Empty) returns (Empty);
  rpc Upsert(stream UpsertChunk) returns (UpsertSummary);
  rpc EndBulk(Empty) returns (BuildSummary);
  rpc Search(SearchRequest) returns (SearchResponse);
  rpc Stats(Empty) returns (StatsResponse);
}
```

`Upsert` é **streaming**: enviar 50k chunks em uma unary call é como o processo morre.
Backpressure explícita, ack a cada N mensagens.

### 2. Layout de dados

```text
<case>/index/
  chunks.lance/        # colunar: chunk_id, doc_id, content_id, text, vector, metadados
  fts/                 # índice full-text
  events.duckdb        # timeline_events (T05)
  manifest.json        # SHA-256 de cada arquivo do índice + model_id + model_sha256
```

O `manifest.json` do índice segue o mesmo canonical JSON de T01. O índice inteiro é
verificável e transportável dentro do bundle Catfish — esse é o argumento forte do arm A.

### 3. Busca híbrida

Vetorial + full-text com reranking. Fusão por RRF com `k = 60`, implementada **no Go**, não no
sidecar: fusão é lógica de negócio e precisa entrar na cobertura e no CRAP.

```go
func fuseRRF(vec, fts []Hit, k int) []Hit   // determinística, empate por chunk_id
```

### 4. Bulk ingestion

`BeginBulk` desativa a construção de índice ANN; `EndBulk` reconstrói uma vez. Medir os dois
caminhos (com e sem adiamento) e reportar o ganho — se for menor que 20%, simplifique e remova
o modo bulk.

### 5. Ciclo de vida do sidecar

- `Open()` sobe o processo se `AutoStart: true`, com porta efêmera escrita em stdout, e faz
  health check com timeout de 10s.
- `Close()` envia SIGTERM e espera 5s antes de SIGKILL. No Windows, `taskkill /T`.
- Órfão: gravar PID em `<case>/index/sidecar.pid`; ao abrir, matar processo órfão da mesma sessão.
- Crash do sidecar durante ingestão ⇒ `Store.UpsertChunks` retorna erro classificado
  `ErrSidecarDown`, e o pipeline de T04 marca retomada, não perda.

## Testes obrigatórios

Todos com **sidecar fake** em Go (`bufconn` gRPC), zero binário externo:

| Teste | Verifica |
|---|---|
| `TestUpsertStreamsInBatches` | 10k chunks ⇒ N mensagens, ack correto |
| `TestUpsertOrderPreserved` | ordem de chunk_id na resposta |
| `TestSidecarDownClassifiedError` | `ErrSidecarDown` e não erro genérico |
| `TestBeginEndBulkCalledOnce` | idempotência |
| `TestFuseRRFDeterministic` | empates resolvidos por chunk_id |
| `TestFuseRRFEmptyLists` | vetorial vazio, fts vazio, ambos vazios |
| `TestSearchAppliesDateFilter` | filtro chega ao request |
| `TestOpenKillsOrphanPID` | pid file de sessão anterior |
| `TestCloseIsIdempotent` | dois `Close()` |

Integração real fica atrás de `//go:build integration`.

## DoD

- [ ] Cobertura de `internal/index/lance` ≥ 80%
- [ ] CRAP máximo ≤ 32
- [ ] `sepia-bench run --arm a --corpus corpus-a` completa nos dois SOs
- [ ] `reports/bench/arm-a/*.json` com todas as métricas de `docs/BENCHMARK-PROTOCOL.md` §4
- [ ] Índice copiado para outra máquina abre e responde sem reindexação (é a promessa do arm)
