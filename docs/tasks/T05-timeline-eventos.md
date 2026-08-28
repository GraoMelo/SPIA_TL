# T05 — Timeline: eventos estruturados, sem LLM no caminho da consulta

| Campo | Valor |
|---|---|
| Fase | 3 |
| Paralelizável | sim (com T06) |
| Agente | builder |
| Depende de | T04 |
| Bloqueia | T07, T08, T09, T10 |

## Objetivo

Uma timeline consultável por intervalo de data em milissegundos, construída por regras
determinísticas, com o índice vetorial atuando apenas como enriquecimento. A regra central:
**nunca montar timeline consultando embeddings a cada pergunta.**

## Modelo de dados

Tabela `timeline_events`, com o schema de `docs/CONTRACTS.md` §2 (`Event`). Índices obrigatórios:

```sql
CREATE INDEX idx_ev_start   ON timeline_events(event_date_start);
CREATE INDEX idx_ev_type    ON timeline_events(event_type, event_date_start);
CREATE INDEX idx_ev_doc     ON timeline_events(doc_id);
CREATE INDEX idx_ev_entity  ON timeline_event_entities(entity_norm, event_date_start);
```

`timeline_event_entities` é tabela de junção normalizada — entidade em coluna JSON não é
indexável de forma decente em nenhum dos três arms.

## Extração de datas — camada determinística primeiro

`internal/timeline/dateparse` com uma tabela de reconhecedores, não uma cascata de `if`:

```go
type dateRule struct {
    ID        string
    Pattern   *regexp.Regexp
    Layout    string
    Precision string
    TZPolicy  string  // explicit | assume_utc | host_local
    Priority  int
}
var dateRules = []dateRule{ /* … */ }
```

Cobrir no mínimo: ISO-8601 com e sem offset, RFC3339, syslog (`Mmm dd HH:MM:SS`, sem ano!),
Windows Event Log, `dd/mm/yyyy` e `mm/dd/yyyy`, formatos por extenso em PT e EN, epoch em
segundos/ms/µs/ns, FILETIME (100ns desde 1601), WebKit/Chrome time (µs desde 1601), timestamps
de MFT e de Prefetch.

### As três armadilhas que arruínam timeline forense

1. **`dd/mm` vs `mm/dd`**: ambíguo em 12/12 dos casos por ano. Nunca adivinhe por locale do host.
   Resolva por: (a) outra data no mesmo documento que desambigue (dia > 12), (b) política do caso
   configurada explicitamente, (c) marcar `ambiguous: true` e **emitir dois eventos candidatos**
   com `confidence` dividida. Adivinhar em silêncio é como laudos morrem.
2. **Syslog sem ano**: inferir do contexto do arquivo (mtime, nome, eventos vizinhos) e registrar
   `year_inferred: true` na proveniência. Nunca assumir o ano corrente.
3. **Fuso**: `TZSource` é campo obrigatório. Um evento sem offset explícito e sem política de caso
   é `assumed_utc`, e isso aparece no laudo. Diferença de 3 horas inverte ordem de causalidade.

## Tipos de evento

Tabela declarativa `eventTypeRules` (padrão de `rules.Evaluate`), com matchers nomeados
individualmente testáveis — `matchesAuthFailure`, `matchesFileDelete`, `matchesLogClear`,
`matchesPersistence`, `matchesExfilHint`, `matchesEncryptionArtifact`, `matchesLateralMovement`.
Cada matcher é função pura `func(evctx) bool`, com teste próprio. Isso é o que mantém CC baixo:
`Evaluate` já caiu de 44 para 23 com exatamente essa técnica.

Taxonomia mínima de `event_type`: `auth_success`, `auth_failure`, `process_exec`, `file_create`,
`file_modify`, `file_delete`, `log_cleared`, `service_install`, `scheduled_task`, `registry_persist`,
`net_connection`, `data_staging`, `exfiltration`, `encryption`, `ransom_note`, `account_created`,
`privilege_escalation`, `document_reference`.

## Onde o modelo entra — e só aí

| Camada | Papel | Pode decidir? |
|---|---|---|
| Regex/regras | data, tipo, entidade catalogável | **sim** |
| NER | entidade em prosa livre | não — sugere, com `confidence` |
| Classificador zero-shot | tipo de evento em texto narrativo | não — só quando nenhuma regra casou, e com `confidence ≤ 0.6` |
| Embedding | recuperar evidência similar | não participa de `Event` |

Todo evento com origem de modelo carrega `Provenance{Kind: "model", ModelID, ModelSHA256}`.
Filtro `--rules-only` gera a timeline **apenas** com eventos de regra — é o modo que vai para o
laudo. Se a timeline "rules-only" for pobre demais para ser útil, o problema está nas regras,
não no modelo.

## Consulta

```go
type TimelineQuery struct {
    From, To   *time.Time
    Types      []string
    Entities   []string
    DocIDs     []string
    MinConf    float64
    RulesOnly  bool
    Order      string // asc | desc
    Limit, Offset int
}

func (t *Timeline) Query(ctx context.Context, q TimelineQuery) ([]Event, error)
func (t *Timeline) Buckets(ctx context.Context, q TimelineQuery, unit string) ([]Bucket, error)
```

`Buckets` agrega por hora/dia/semana para renderizar a linha do tempo sem trazer 2 milhões de
eventos. Meta de latência: **p95 < 50 ms** para janela de 30 dias em 5 milhões de eventos.
Nenhuma chamada de modelo dentro de `Query` ou `Buckets` — teste garante isso com um Embedder
que entra em pânico se chamado.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestDateRulesTable` | ≥ 60 casos, um por formato + bordas |
| `TestAmbiguousDateEmitsTwoCandidates` | `03/04/2026` sem desambiguação |
| `TestAmbiguousResolvedBySibling` | `13/04` no mesmo doc resolve `dd/mm` |
| `TestSyslogYearInference` | e `year_inferred` na proveniência |
| `TestFiletimeConversion` | vetores conhecidos, incluindo 0 e máximo |
| `TestTZSourceAlwaysSet` | nenhum evento com `tz_source` vazio |
| `TestEventIDIdempotent` | reprocessar o mesmo chunk não duplica evento |
| `TestEventTypeMatchers` | um teste por matcher, positivo e negativo |
| `TestQueryNeverCallsModel` | Embedder que dá panic |
| `TestRulesOnlyExcludesModelEvents` | filtro |
| `TestBucketsBoundaryInclusive` | evento exatamente em `From` e em `To` |
| `TestQueryOrderStable` | empate de timestamp resolve por `event_id` |

## DoD

- [ ] Cobertura de `internal/timeline` ≥ 85%
- [ ] CRAP máximo ≤ 32; `Evaluate`-like functions com CC ≤ 25
- [ ] p95 de `Query` medido e registrado com 5M eventos sintéticos
- [ ] `--rules-only` produz timeline não vazia em `corpus-b`
