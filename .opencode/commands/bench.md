---
description: Executa o protocolo de benchmark para um arm.
agent: benchmarker
---

Execute o benchmark do arm $ARGUMENTS conforme `docs/BENCHMARK-PROTOCOL.md`.

```bash
sepia-bench gen-corpus --kind a   --seed 42 --out ./corpora/corpus-a
sepia-bench gen-corpus --kind gap --seed 42 --out ./corpora/corpus-gap
sepia-bench run   --arm $ARGUMENTS --corpus ./corpora/corpus-a --runs 3 --out reports/bench/arm-$ARGUMENTS
sepia-bench query --arm $ARGUMENTS --suite golden --repeat 500
```

Registre fingerprint de hardware, `corpus_location`, `GOMAXPROCS`, `GOMEMLIMIT`, `model_id` e
`model_sha256`. Descarte a primeira execução. Reporte mediana e IQR.

Rode também `corpus-gap` e reporte precisão, recall e a matriz de confusão por `gap_kind`.

Não compare com outros arms nesta execução — a comparação é feita por `sepia-bench compare`,
com verificação de fingerprint.
