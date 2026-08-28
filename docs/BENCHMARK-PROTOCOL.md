# BENCHMARK-PROTOCOL.md — Medição dos 3 arms

## 1. Por que monorepo e não 3 repositórios

Três repositórios separados produzem três parsers, três chunkers e três definições de "evento".
O benchmark então mede a diferença entre as implementações inteiras, não entre os índices —
e nenhuma conclusão é transferível. Regra: **um repositório, uma ingestão, três `index.Store`**,
desenvolvidos em worktrees paralelas (`arm/a-lance`, `arm/b-qdrant`, `arm/c-native`) e mesclados
atrás da mesma interface. Se um arm precisar mudar algo acima da interface, isso é um achado do
benchmark e vira ADR — não um patch local.

## 2. Os três arms

| Arm | Índice | Embeddings | Timeline | Hipótese sob teste |
|---|---|---|---|---|
| **A — lance** | LanceDB embutido, via sidecar `sepia-index` (Rust/Python, gRPC) | encoderfile | DuckDB | Portabilidade e simplicidade operacional sem servidor de banco |
| **B — qdrant** | Qdrant em Docker, `github.com/qdrant/go-client` | encoderfile + BGE-M3 | PostgreSQL | Escala e busca híbrida com bulk ingestion otimizada |
| **C — native** | 100% Go, CGO-free: SQLite FTS5 (`modernc.org/sqlite`) + varredura vetorial sobre shards mmap | `deterministic` e encoderfile | mesmo SQLite | **Braço de controle**: embeddings adicionam recall real sobre BM25 + regras? |

O arm C existe para responder a pergunta que ninguém faz: se BM25 + regras determinísticas
entregam 95% do recall a 10× a velocidade e 1/20 do disco, os arms A e B estão pagando por nada
no seu corpus. Se ele perder feio, você ganhou uma justificativa medida para a complexidade.

## 3. Corpora

| Corpus | Composição | Tamanho | Uso |
|---|---|---|---|
| `corpus-mini` | 500 arquivos sintéticos, seed 42 | ~50 MB | CI, smoke, determinismo |
| `corpus-a` | 50.000 arquivos sintéticos: 60% texto/log, 25% ofimática, 10% PDF textual, 5% PDF escaneado | ~40 GB | throughput |
| `corpus-b` | coleta DFIR real anonimizada | variável | qualidade |
| `corpus-gap` | `corpus-mini` + ground truth injetado (ver §6) | ~60 MB | precisão de gap |

Geradores em `internal/testdata/gen`, determinísticos por seed. `corpus-a` **não** vai para o git.

## 4. Métricas obrigatórias

**Ingestão**
- `files_per_sec`, `mb_per_sec`, `chunks_per_sec`, `embed_per_sec`
- tempo total dividido em: parse, chunk, embed, upsert, build de índice
- pico de RSS por processo (Go, sidecar de modelo, banco)
- bytes em disco do índice / bytes do corpus

**Consulta** — p50/p95/p99 sobre 500 execuções, 5 classes:
1. termo exato (`CVE-2026-1234`, SHA-256, IP, nome de função C)
2. semântica vaga ("credenciais expostas no período")
3. intervalo de datas puro (`timeline_events` entre X e Y)
4. híbrida (data + entidade + semântica)
5. filtro por entidade com alta cardinalidade

**Qualidade**
- `recall@10`, `MRR@10` contra golden set de 200 pares consulta→documento
- gap detection: precisão, recall e F1 contra `corpus-gap`
- falso-positivo de gap por 1.000 arquivos (métrica de vergonha: gap falso destrói laudo)

**Operação**
- cold start até primeira resposta
- tempo de rebuild total do índice
- comportamento sob `kill -9` no meio da ingestão: retomada é limpa?

## 5. Procedimento

```bash
# 3 execuções por arm por plataforma; reporta mediana; descarta a primeira (aquecimento)
sepia-bench run --arm a --corpus corpus-a --runs 3 --seed 42 --out reports/bench/arm-a
sepia-bench compare reports/bench/arm-{a,b,c} --out reports/bench/summary.md
```

Registrar sempre no report: CPU, núcleos, RAM, tipo de disco, SO e build, versão do Go,
`model_id` + `model_sha256`, commit do arm. Comparar números entre hardwares diferentes é
proibido — o `compare` recusa runs com `hardware_fingerprint` divergente sem `--force`.

Windows 11 e WSL2 são medidos **separadamente**. E/S de `/mnt/c` a partir do WSL é lenta e
distorce tudo: nas execuções WSL o corpus fica no sistema de arquivos do WSL, e isso é
registrado em `corpus_location` no report.

## 6. Ground truth de gap (`corpus-gap`)

Construir a partir de um corpus completo e então **remover deliberadamente**, registrando o
gabarito em `corpus-gap/ground-truth.json`:

| Cenário injetado | Quantidade | O que o sistema deve detectar |
|---|---|---|
| Arquivos apagados, mas citados em outros documentos | 40 | `referenced_missing` |
| Arquivos apagados com registro em journal/MFT | 40 | `journal_orphan` |
| Log truncado no meio (evento 1102) | 10 | `log_cleared` |
| Renomeação em massa com extensão de ransomware | 200 | `mass_rename` |
| Arquivo presente com hash divergente do manifesto | 15 | `hash_mismatch` |
| Buraco temporal > 6h em log contínuo | 8 | `temporal_hole` |
| Ruído: arquivo legitimamente ausente (fora do escopo) | 30 | **não** deve gerar gap |

Meta de aceite: recall ≥ 0,90 e precisão ≥ 0,95 em `corpus-gap`. Precisão pesa mais que recall:
um gap inventado é pior que um gap perdido.

## 7. Critério de decisão

Ao fim de T10, escolher **um** arm para produção com base em, nesta ordem:

1. precisão de gap ≥ 0,95 (eliminatório)
2. `recall@10` dentro de 3 pp do melhor arm (eliminatório)
3. p95 de consulta híbrida
4. throughput de ingestão
5. custo operacional (o arm C não tem servidor para manter; isso vale pontos)

Empate técnico dentro de 10% resolve pelo item 5. Os arms não escolhidos permanecem no
repositório atrás da interface por, no mínimo, um ciclo de release — arm morto não se apaga
antes de a decisão sobreviver ao primeiro caso real.
