# T13 — Gate CRAP e ciclo de refatoração até a margem

| Campo | Valor |
|---|---|
| Fase | 6 |
| Paralelizável | não |
| Agente | refactorer |
| Depende de | T12 |
| Bloqueia | T14 |

## Objetivo

Manter `CRAP > 60` como falha de build e refatorar até que nenhuma função ultrapasse o limite,
sem mudar comportamento observável.

```text
CRAP = CC² × (1 − cobertura)³ + CC
```

## Consequência aritmética que decide o design

| Cobertura da função | CC máximo com CRAP ≤ 60 |
|---|---|
| 50% | 18 |
| 60% | 23 |
| **70%** | **32** |
| 80% | 44 |
| 90% | 56 |
| 100% | 60 |

Exemplo prático: função com CC 35 e 70% de cobertura dá `35² × 0,027 + 35 = 68,1` ⇒ **reprova**.
A mesma função com 100% dá 35 ⇒ passa. Só existem dois caminhos: cobrir mais ou dividir.
Aumentar o limiar do gate não é caminho.

Faixas para relatório: 0–5 excelente, 6–15 aceitável, 16–30 problemático, > 30 crítico.

## Estado herdado

O gate já passa hoje: 315 funções aceitáveis, 6 em atenção, 0 críticas. As 6 em atenção
(CC 30–35 com 100% de cobertura) são refatorações opcionais e continuam sendo:

| Função | CC |
|---|---|
| `bundle.scanArchive` | 35 |
| `operation.Analyze` | 34 |
| `operation.validateManifest` | 31 |
| `bundle.Validate` | 31 |
| `operation.consolidate` | 30 |
| `app.runParseAndNormalize` | 30 |

**Atenção:** essas funções só passam porque estão em 100%. Se qualquer código novo dentro delas
derrubar a cobertura para 70%, todas as seis reprovam de uma vez (CC 30 a 70% dá 54,3 — passa;
CC 35 dá 68,1 — falha). Ou seja: `bundle.scanArchive` e `operation.Analyze` estão a um teste
quebrado de bloquear o build. Refatorá-las agora é seguro; deixá-las é uma dívida com gatilho.

## Procedimento de refatoração

Para cada função acima do limite, nesta ordem:

1. **Congelar o comportamento.** Escrever testes de caracterização que capturam a saída atual,
   incluindo erros e ordem. Só então mexer.
2. **Escolher a técnica pelo formato do problema:**

| Sintoma | Técnica | Precedente neste repositório |
|---|---|---|
| Switch grande | tabela declarativa `[]rule` + `context` struct + helper | `inventory.Route`: CC 59 → 4 |
| Predicados compostos | extrair `matchesX` nomeados + tabela de matchers | `rules.Evaluate`: CC 44 → 23 |
| Função fazendo N coisas | extrair `setupX`/`buildX`/`verifyX` | `app.Analyze`: CC 42 → 28 |
| Loop com validação e coleta juntos | separar `buildWanted`/`verifyCollected`/`appendUncollected` | `bundle.validatePayloads`: CC 37 → 5 |
| `markerErr` + early returns | erro único acumulado, retorno no fim | `runParseAndNormalize` |

3. **Rodar os testes de caracterização.** Zero diferença. Se algo mudou, reverta — não "ajuste
   o teste".
4. **Reexecutar cobertura e CRAP.** Extrair função nova sem teste **derruba** a cobertura do
   pacote e pode piorar o CRAP total. Refatoração sem teste da parte extraída é meia refatoração.
5. **`go vet` e `go test -race`.**

## Regressões conhecidas — não repetir

Aprendizados pagos nas refatorações anteriores, que valem como checklist:

- `defer closeController` precisa ser registrado **antes** do check de `resume`. Extrair o setup
  moveu o `defer` para depois e quebrou a retomada.
- `setupWorkspace` recebe `*AnalyzeOptions` (ponteiro) porque `applyStoredOptions` muta as opções
  e o chamador precisa enxergar. Passar por valor compila e falha em runtime.
- A closure `fail` recebe `*AnalyzeResult` para devolver estado parcial; extrair sem isso perde
  o resultado parcial em caminho de erro.
- `matchesCron` **não** exige ação de escrita para comando `crontab` — a extração alterou a
  semântica original e foi preciso restaurar. Semântica de matcher é comportamento, não detalhe.
- Ao trocar `markerErr` + early return por erro único, o `return` final precisa retornar `err`,
  não `nil`. Esse bug passou despercebido uma vez.
- Campo de struct que só existia para a versão antiga (`archivePath` em `wantedPayload`) e
  parâmetro que ficou sem uso (`fail` em `runParseAndNormalize`) devem ser removidos, não mantidos
  "por via das dúvidas".

## Execução

```bash
sh ./scripts/crap.sh 60.0
```
```powershell
.\scripts\crap.ps1 -Threshold 60.0 -Output crap-report.json
```

Escopo: exclui `_test.go` e `internal/ui`. Cobertura vem de `./cmd/... ./internal/...`.
Saídas: `reports/crap-report.json`, `.csv`, `.md`, ordenadas por score decrescente.

## Testes do próprio analisador

| Teste | Verifica |
|---|---|
| `TestCCCountsOperators` | `&&` e `\|\|` contam; base 1 |
| `TestCCIgnoresNestedClosures` | `func literal` não percorrido |
| `TestCoverageAssignedByLineRange` | bloco atribuído à função que o contém |
| `TestCoverpkgDuplicateBlocksDedup` | mantém maior contador |
| `TestCRAPFormula` | vetores: (CC 30, 100%) = 30; (CC 35, 70%) = 68,1; (CC 4, 100%) = 4 |
| `TestGateFailsAboveThreshold` | código de saída |
| `TestExcludesUIAndTestFiles` | escopo |

## DoD

- [ ] `scripts/crap.sh 60.0` retorna 0 com **0 críticas**
- [ ] Nenhuma função nova com CC > 32
- [ ] As 6 funções em atenção: refatoradas ou com decisão explícita registrada em
      `reports/tasks/T13.json` reconhecendo o gatilho descrito acima
- [ ] Testes de caracterização versionados para toda função refatorada
- [ ] `reports/crap-report.{json,csv,md}` atualizados e anexados ao CI
