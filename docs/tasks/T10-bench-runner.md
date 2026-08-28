# T10 — Runner de benchmark e decisão de arm

| Campo | Valor |
|---|---|
| Fase | 5 |
| Paralelizável | não |
| Agente | benchmarker |
| Depende de | T03, T07, T08, T09 |
| Bloqueia | T14 |

## Objetivo

Produzir números comparáveis entre os três arms nos dois SOs, e uma decisão escrita com
critério pré-registrado. Critério definido **antes** de ver os números — senão o benchmark vira
justificativa da preferência que você já tinha.

## Entregáveis

```text
cmd/sepia-bench/{main.go,run.go,compare.go,corpus.go,golden.go}
internal/testdata/gen/{corpus.go,gap.go}    # geradores determinísticos por seed
reports/bench/{arm-a,arm-b,arm-c}/*.json
reports/bench/summary.md
docs/ADR-002-arm-selection.md
```

## Especificação

### 1. CLI

```bash
sepia-bench gen-corpus --kind a --seed 42 --out ./corpora/corpus-a
sepia-bench gen-corpus --kind gap --seed 42 --out ./corpora/corpus-gap
sepia-bench run --arm a --corpus ./corpora/corpus-a --runs 3 --out reports/bench/arm-a
sepia-bench query --arm a --suite golden --repeat 500
sepia-bench compare reports/bench/arm-a reports/bench/arm-b reports/bench/arm-c \
  --out reports/bench/summary.md
```

`gen-corpus` é determinístico: mesma seed ⇒ mesmos arquivos, mesmos bytes, mesmos timestamps.
Teste que prova isso comparando o SHA-256 do conjunto gerado duas vezes.

### 2. Fingerprint de hardware

Todo report inclui:

```json
{
  "hardware_fingerprint": "sha256 de cpu_model+cores+ram+disk_type+os+kernel",
  "cpu_model": "...", "cores": 8, "ram_gb": 32, "disk": "nvme",
  "os": "windows 11 26100" | "wsl2 ubuntu 26.04 kernel …",
  "go": "1.24.6", "commit": "...", "arm": "a",
  "model_id": "sepia-embed-mini", "model_sha256": "...",
  "corpus_location": "wsl-native" | "mnt-c" | "windows-native"
}
```

`compare` **recusa** runs com fingerprint diferente sem `--force`, e quando forçado escreve um
aviso em destaque no topo do `summary.md`. Comparação entre hardwares distintos é a forma mais
comum de conclusão errada em benchmark.

### 3. Suíte de consultas golden

`internal/testdata/golden/queries.json`: 200 pares consulta→documento relevante, distribuídos
nas 5 classes de `docs/BENCHMARK-PROTOCOL.md` §4. Construção: extrair de `corpus-b` documentos
com fato verificável, escrever a consulta a partir do fato (não do texto), e validar manualmente.
Consulta escrita copiando frases do documento mede overfitting de tokenização, não recall.

Métricas: `recall@10`, `MRR@10`, e — importante para forense — `recall@1` para a classe de
termo exato, onde a resposta certa é única e a segunda posição já é falha operacional.

### 4. Aquecimento e ruído

- 3 execuções por combinação, a primeira descartada.
- Entre execuções, limpar cache de página quando possível (`sync; echo 3 > /proc/sys/vm/drop_caches`
  no WSL; no Windows, documentar que não é possível e reportar como limitação).
- Reportar **mediana e IQR**, nunca só a média. Uma média de 3 execuções com um outlier de GC
  não diz nada.
- Fixar `GOMAXPROCS` e registrar. Fixar `GOGC` ou usar `GOMEMLIMIT` e registrar.

### 5. Perfilamento

Ativar `-cpuprofile` e `-memprofile` na execução marcada `--profile`, guardar em
`reports/bench/<arm>/pprof/`. Para cada arm, incluir no summary as 5 funções de maior tempo.
Se a função mais cara for `runtime.mallocgc` ou `syscall.Read`, o gargalo não é o índice — é
alocação ou I/O, e otimizar o índice não vai ajudar.

### 6. Decisão

`docs/ADR-002-arm-selection.md` preenchido com a ordem de critérios já fixada em
`docs/BENCHMARK-PROTOCOL.md` §7:

1. precisão de gap ≥ 0,95 (eliminatório)
2. `recall@10` dentro de 3 pp do melhor (eliminatório)
3. p95 de consulta híbrida
4. throughput de ingestão
5. custo operacional

O ADR deve conter uma seção **"o que teria mudado a decisão"** — qual valor, se diferente,
inverteria a escolha. Se não houver resposta, o critério não estava operacional.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestGenCorpusDeterministic` | mesma seed ⇒ mesmo hash de conjunto |
| `TestGenGapGroundTruthMatchesInjection` | gabarito bate com o que foi removido |
| `TestFingerprintStable` | mesma máquina ⇒ mesmo fingerprint |
| `TestCompareRejectsMixedFingerprints` | sem `--force` |
| `TestMetricsMedianAndIQR` | contra valores conhecidos |
| `TestRecallAtKComputation` | casos de borda: 0 relevantes, todos relevantes, K > resultados |
| `TestGoldenSuiteWellFormed` | 200 entradas, sem duplicata, todas com doc existente |

## DoD

- [ ] 3 arms × 2 SOs × 3 execuções concluídas e versionadas
- [ ] `summary.md` com tabelas de todas as métricas de §4 do protocolo
- [ ] `ADR-002` escrito, com a seção "o que teria mudado a decisão"
- [ ] Cobertura de `cmd/sepia-bench` ≥ 70%
- [ ] Nenhuma comparação forçada sem aviso no report
