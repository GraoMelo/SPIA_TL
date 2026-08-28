---
description: Roda o gate CRAP e refatora as funções reprovadas.
agent: refactorer
---

Rode o gate CRAP com limiar $ARGUMENTS (padrão 60.0) e trate as reprovações.

```bash
sh ./scripts/crap.sh ${ARGUMENTS:-60.0}
```

Para cada função acima do limite:
1. Testes de caracterização primeiro.
2. Refatore pela técnica adequada ao sintoma (tabela, matcher extraído, setup/build/verify,
   erro único acumulado).
3. Testes de caracterização sem diferença.
4. Cobertura e CRAP reavaliados.
5. `go vet` e `go test -race`.

Lembre o teto por cobertura: a 70%, CC 33 já reprova. A 100%, o teto é CC 60.
Não altere limiar, escopo de exclusão nem o analisador.

Ao final, liste antes/depois de CC e CRAP por função e confirme 0 críticas.
