---
description: Roda todos os gates do harness e falha ruidosamente.
agent: reviewer
---

Rode todos os gates e reporte o resultado de cada um, sem consertar nada.

```bash
go build ./...
go vet ./...
go test -count=1 ./cmd/... ./internal/...
go test -count=1 -race ./internal/...
sh ./scripts/coverage.sh
sh ./scripts/crap.sh 60.0
git diff --check
```

Para cada gate: PASS ou FAIL, e em caso de FAIL o arquivo e a linha responsáveis.
Depois, audite o checklist do agente reviewer contra a tarefa $ARGUMENTS.

Não proponha correções. Diga o que está errado.
