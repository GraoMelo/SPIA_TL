# T12 — Cobertura: piso de 70% com catraca, sem destruir os 100% existentes

| Campo | Valor |
|---|---|
| Fase | 6 (mas verificação contínua desde T00) |
| Paralelizável | não |
| Agente | tester |
| Depende de | todas as tarefas de implementação |
| Bloqueia | T13, T14 |

## Discordância registrada antes de começar

O pedido foi "incrementar os testes unitários até ter 70% de cobertura". No estado atual,
`internal/app`, `internal/inventory`, `internal/rules` e `internal/bundle` estão em **100%**, e
o agregado de `./cmd/... ./internal/...` também. Adotar "70% agregado" como meta seria autorizar
uma queda de 30 pontos — e, na prática, é o que acontece: a métrica agregada dá permissão para
não testar o código novo enquanto os pacotes antigos sustentam a média.

Portanto o alvo implementado aqui é **70% como piso por pacote novo, com catraca**, e
**100% preservado** onde já existe. Se a intenção era realmente reduzir a exigência global,
isso precisa de decisão explícita em ADR, não de uma configuração de gate.

## Modelo de piso

`reports/coverage-floor.json`:

```json
{
  "schema": 1,
  "default_new_package": 0.70,
  "packages": {
    "github.com/armorking/sepia/internal/app": 1.0,
    "github.com/armorking/sepia/internal/inventory": 1.0,
    "github.com/armorking/sepia/internal/rules": 1.0,
    "github.com/armorking/sepia/internal/bundle": 1.0,
    "github.com/armorking/sepia/internal/evidence": 0.90,
    "github.com/armorking/sepia/internal/ingest": 0.85,
    "github.com/armorking/sepia/internal/timeline": 0.85,
    "github.com/armorking/sepia/internal/gapdetect": 0.85,
    "github.com/armorking/sepia/internal/platform": 0.85,
    "github.com/armorking/sepia/internal/modelclient": 0.85,
    "github.com/armorking/sepia/internal/index/native": 0.85,
    "github.com/armorking/sepia/internal/index/lance": 0.80,
    "github.com/armorking/sepia/internal/index/qdrant": 0.80,
    "github.com/armorking/sepia/cmd/sepia-bench": 0.70
  },
  "excluded": ["github.com/armorking/sepia/internal/ui"]
}
```

Regras da catraca:
- medido < piso ⇒ **falha**
- medido > piso ⇒ o gate **sobe o piso** e escreve o arquivo (commit automático em CI é opcional,
  mas a alteração aparece no diff)
- baixar um piso exige commit isolado, tocando só esse arquivo, com justificativa no corpo da
  mensagem. Revisor humano obrigatório.

## Implementação

`scripts/tools/coverfloor/main.go`:

```go
// lê o perfil, agrega por pacote, compara com o floor, atualiza e reporta
func aggregateByPackage(profile string) (map[string]float64, error)
func compareWithFloor(measured, floor map[string]float64, def float64) ([]Violation, []Raise)
```

Escrever esse comparador como tabela e funções puras, não como um `main` de 200 linhas — este
código também passa pelo gate CRAP dele mesmo.

### Comandos

```bash
covFile="cover-$$.out"
go test -count=1 -covermode=count "-coverprofile=$covFile" ./cmd/... ./internal/...
go run ./scripts/tools/coverfloor -profile "$covFile" -floor reports/coverage-floor.json -update
mv "$covFile" reports/
```

```powershell
$covFile = "cover-$PID.out"
go test -count=1 -covermode=count "-coverprofile=$covFile" ./cmd/... ./internal/...
go run ./scripts/tools/coverfloor -profile $covFile -floor reports/coverage-floor.json -update
Move-Item -Force $covFile reports/
```

Lembretes que já custaram tempo: aspas obrigatórias em `"-coverprofile=$covFile"` no PowerShell;
perfil gerado na raiz e movido depois porque o Windows pode não gravar em subdiretório; nome com
PID para não colidir entre execuções paralelas; escopo `./cmd/... ./internal/...` e nunca `./...`.

## Estratégia para subir cobertura sem inflar

A ordem correta é: **testar o que o CRAP aponta primeiro**. O relatório ordena funções por score;
essa ordem é a lista de trabalho. Cobrir uma função de CC 30 vale mais que cobrir dez getters.

Padrões que funcionam neste código base:
- **Tabela de casos** para matchers e roteadores (foi assim que `rules` e `inventory` chegaram a 100%).
- **Injeção de dependência** (`Clock`, `Embedder`, `Store` falsos) para tornar testável o que
  hoje depende de tempo, rede e disco.
- **Testar o caminho de erro**, não só o feliz: `os.Open` que falha, JSON malformado, contexto
  cancelado, disco cheio (`io.ErrShortWrite`). Em código forense, o caminho de erro é metade do valor.
- **`t.Parallel()`** onde não há estado compartilhado — cobertura sobe e a suíte não fica lenta.

Antipadrões proibidos: teste que só chama a função e ignora o retorno; teste com `if err != nil
{ t.Skip() }`; asserção só de "não deu panic"; cobrir código morto em vez de removê-lo.

## Testes do próprio gate

| Teste | Verifica |
|---|---|
| `TestAggregateByPackage` | perfil sintético com 3 pacotes |
| `TestDedupCoverpkgBlocks` | blocos repetidos por `-coverpkg`, mantém maior contador |
| `TestFloorViolationDetected` | pacote abaixo do piso |
| `TestFloorRaisedOnImprovement` | arquivo atualizado |
| `TestNewPackageUsesDefault` | pacote ausente no floor |
| `TestExcludedPackageIgnored` | `internal/ui` |

## DoD

- [ ] Nenhum pacote abaixo do piso
- [ ] Nenhum pacote pré-existente regrediu
- [ ] `reports/coverage-floor.json` atualizado e commitado
- [ ] `reports/tasks/T12.json` com a cobertura por pacote antes/depois
- [ ] Discordância acima registrada em `deviations` se a decisão for outra
