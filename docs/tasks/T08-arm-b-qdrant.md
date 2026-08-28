# T08 — ARM B: Qdrant em Docker com bulk ingestion otimizada

| Campo | Valor |
|---|---|
| Fase | 4 |
| Branch | `arm/b-qdrant` |
| Paralelizável | sim (com T07, T09) |
| Agente | builder |
| Depende de | T04, T05, T06 |
| Bloqueia | T10 |

## Hipótese sob teste

Um motor vetorial dedicado, com bulk upload paralelizado e construção de HNSW adiada, entrega o
maior throughput de ingestão e a melhor busca híbrida em escala — e o custo é operar um serviço.

## Entregáveis

```text
internal/index/qdrant/{store.go,bulk.go,filters.go,config.go,*_test.go}
deploy/qdrant/docker-compose.yml
deploy/qdrant/config.yaml
scripts/qdrant-up.{sh,ps1}
```

## Especificação

### 1. Coleção e payload

```go
type collectionSpec struct {
    Name        string
    Dim         int          // do model registry (T03), nunca hardcoded
    Distance    string       // "Cosine" com vetores normalizados
    OnDisk      bool         // vetores em disco para corpora grandes
    HNSWM       int
    EFConstruct int
}
```

Índices de payload criados **antes** da carga, não depois: `doc_id` (keyword),
`source_type` (keyword), `event_date_start` (datetime/integer), `entities` (keyword, multi),
`content_id` (keyword). Criar índice de payload depois de 5M pontos custa uma tarde.

### 2. Bulk

O caminho que importa medir:

```go
func (s *Store) BeginBulk(ctx context.Context) error  // hnsw_config.m = 0  (desliga construção)
func (s *Store) EndBulk(ctx context.Context) error    // restaura m, aguarda indexação, confirma status green
```

Upload em batches (256–1024 pontos), N workers paralelos, `wait=false` durante a carga e um
`wait=true` único no fim. Retry com backoff em 429/5xx; jamais retry cego em 4xx.

Medir e reportar a diferença entre: (a) upsert ponto a ponto, (b) batch sem adiar HNSW,
(c) batch com HNSW adiado. Se (c) não for pelo menos 3× (a), algo está errado na configuração —
investigue antes de aceitar o número.

### 3. Busca híbrida

Qdrant com vetor denso + esparso (BGE-M3 produz ambos do mesmo backbone) e fusão por RRF.
Se o modelo escolhido em T03 for o MiniLM denso, o arm B usa denso + filtro por keyword e a
comparação com o arm A precisa registrar essa assimetria explicitamente no report — comparar
híbrido real contra denso puro e chamar de empate é fraude estatística silenciosa.

### 4. Filtros

`filters.go` traduz `index.Query` para o filtro do Qdrant. Função pura, sem cliente, 100%
testável offline. Cobrir: intervalo de datas aberto de um lado, lista de entidades vazia,
combinação `must`/`should`/`must_not`, e limite de cardinalidade que degrada para pós-filtro.

### 5. Operação

- `docker-compose.yml` com volume nomeado, healthcheck e limites de memória explícitos.
- Sem porta exposta em `0.0.0.0`: bind em `127.0.0.1` — é uma coleta forense, não um serviço.
- Snapshot da coleção como parte do bundle do caso; documentar tamanho e tempo.
- No Windows, Qdrant roda no Docker Desktop com backend WSL2. Medir o custo de I/O dessa camada
  e reportar separadamente — é o principal risco de o arm B parecer pior do que é.

## Testes obrigatórios

Com servidor HTTP falso (`httptest`) e cliente gRPC falso; zero Docker no gate:

| Teste | Verifica |
|---|---|
| `TestFilterTranslationTable` | 25 casos de `Query` → filtro |
| `TestFilterOpenEndedRange` | só `From`, só `To` |
| `TestBulkDisablesAndRestoresHNSW` | ordem das chamadas |
| `TestBulkBatchSizeRespected` | 10k pontos, batch 512 |
| `TestRetryOn429` | backoff e limite de tentativas |
| `TestNoRetryOn400` | |
| `TestPayloadIndexesCreatedBeforeUpsert` | ordem |
| `TestDimFromRegistryNotHardcoded` | trocar modelo muda a coleção |
| `TestEndBulkWaitsForGreen` | status intermediário `yellow` |

## DoD

- [ ] Cobertura de `internal/index/qdrant` ≥ 80%
- [ ] CRAP máximo ≤ 32
- [ ] Números de (a)/(b)/(c) de bulk registrados em `reports/bench/arm-b/bulk.json`
- [ ] Assimetria denso vs híbrido declarada no report se existir
- [ ] Custo de I/O do Docker Desktop/WSL2 medido em Windows
