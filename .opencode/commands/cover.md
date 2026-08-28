---
description: Sobe a cobertura de um pacote até o piso, priorizando pelo relatório CRAP.
agent: tester
---

Suba a cobertura de $ARGUMENTS até o piso definido em `reports/coverage-floor.json`.

```bash
covFile="cover-$$.out"
go test -count=1 -covermode=count "-coverprofile=$covFile" ./cmd/... ./internal/...
go tool cover -func="$covFile" | grep "$ARGUMENTS"
go run ./scripts/tools/coverfloor -profile "$covFile" -floor reports/coverage-floor.json
mv "$covFile" reports/
```

Ordene o trabalho pelo `reports/crap-report.md`: a função com maior score primeiro.
Não invente teste para inflar número — se uma função é intestável, diga e proponha a mudança
de design que a torna testável.

Ao final, mostre a cobertura do pacote antes e depois e confirme que nenhum outro pacote regrediu.
