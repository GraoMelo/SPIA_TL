# AGENTS.md — Diretivas do Harness SEPIA-TL

Instruções obrigatórias para qualquer agente operando neste repositório via opencode.
Violação de diretiva = tarefa reprovada, independente de os testes passarem.

## 1. Ambiente

- Go **1.24.6**. Módulo `github.com/armorking/sepia`.
- Alvos suportados: **Windows 11 x64 nativo** e **WSL2 Ubuntu 26.04 x64**. Ambos são de primeira classe.
- Escopo de teste e cobertura: `./cmd/... ./internal/...`. **Nunca `./...`** — `scripts/tools/*` não tem testes e derruba o agregado para ~94,5%.
- `internal/ui` é excluído de cobertura e de CRAP (CGO/Fyne).
- Todo código novo do pipeline de ingestão/índice/timeline é **CGO-free**. Se uma dependência exigir CGO, ela vira sidecar de processo, não import.

### Armadilhas de shell já pagas com sangue

| Situação | Regra |
|---|---|
| PowerShell + coverprofile | `go test "-coverprofile=$covFile" ...` — sem aspas o PS quebra o argumento no `.out` |
| PowerShell + `-run` com alternância | `go test -run 'A\|B'` com **aspas simples**, senão o `\|` vira pipeline |
| Windows + coverprofile em subdiretório | `go test -coverprofile=reports/x.out` pode **não gravar o arquivo**. Gere na raiz e mova depois |
| Colisão de perfis em execução paralela | Nome do arquivo de perfil inclui PID: `cover-$PID.out` |
| CRLF | `git diff --check` só pode acusar CRLF. Qualquer outro warning bloqueia |

## 2. Gates duros

Uma tarefa só fecha quando **todos** passam, na ordem:

```text
1. go build ./...
2. go vet ./...
3. go test -count=1 ./cmd/... ./internal/...
4. go test -count=1 -race ./internal/...            (novos pacotes concorrentes)
5. cobertura: piso por pacote (ver §5) + catraca
6. CRAP: gate duro em 60,0 (scripts/crap.sh 60.0)
7. git diff --check limpo (só CRLF tolerado)
8. reports/tasks/Txx.json escrito e válido
```

## 3. Regras de arquitetura

1. **Nenhum modelo generativo no caminho probatório.** Encoders (embedding, sequence
   classification, token classification) e regras determinísticas produzem evidência.
   Um LLM, se existir, só redige texto para humano e nunca alimenta `Event`, `Gap` ou `Manifest`.
2. **Modelo é opinião, regra é fato.** Todo `Event` e todo `Gap` carrega `provenance[]` com
   `rule_id` ou `model_id` + `model_sha256`. Registro sem proveniência é bug.
3. **Sidecar, não import.** Encoderfile/Qdrant/LanceDB falam por HTTP ou gRPC em loopback,
   atrás das interfaces de `internal/evidence`. Trocar de arm não pode tocar em `internal/ingest`.
4. **Determinismo.** Mesmo corpus + mesma versão de modelo + mesma seed ⇒ mesmos IDs, mesma ordem,
   mesmos hashes. Ordenação instável, `map` iterado sem sort e `time.Now()` fora de um `Clock`
   injetável são reprovação automática.
5. **Fail-closed na extração.** Verificar hashes, root Merkle e assinatura **antes** de criar
   qualquer arquivo. Staging primeiro, publicação depois. Paths absolutos, volumes, `..`,
   links e tipos TAR não suportados são rejeitados.
6. **Compatibilidade de bundle é contrato.** `catfish-merkle-file-v2` não muda. Qualquer mudança
   de algoritmo exige novo identificador de algoritmo e vetores de teste novos.

## 4. Regras de código

- Erro único acumulado e retornado no fim, em vez de `markerErr` + early return espalhado
  (padrão já aplicado em `runParseAndNormalize` e `runEpisodesInsightsExport`).
- Switch com mais de ~8 casos vira **tabela declarativa** (padrão `routeRules []routeRule`
  que levou `inventory.Route` de CC=59 para CC=4).
- Predicado composto vira função `matchesX` nomeada e testável (padrão `rules.Evaluate`).
- Função com mais de 3 responsabilidades vira `setupX`/`buildX`/`verifyX` (padrão `app.Analyze`).
- `defer` de fechamento é registrado **antes** de qualquer early return que dependa dele
  (regressão real já corrigida em `Analyze`/`closeController`).
- Ponteiro quando a função muta opções que o chamador precisa enxergar (`*AnalyzeOptions`).
- Parâmetro não usado é removido, não silenciado.
- Sem campo morto em struct (`archivePath` já foi removido de `wantedPayload`).

## 5. Cobertura

Piso **70%** por pacote novo, com catraca: a cobertura de um pacote **nunca decresce**.
Pacotes hoje em 100% (`internal/app`, `internal/inventory`, `internal/rules`, `internal/bundle`)
permanecem em 100%. 70% agregado **não** é meta — é chão para código novo.

O arquivo `reports/coverage-floor.json` guarda o piso vigente por pacote. O gate compara
o valor medido com o piso e sobe o piso quando a medição é maior. Baixar um piso exige
commit separado com justificativa no corpo da mensagem.

## 6. CRAP

```text
CRAP = CC² × (1 − cobertura)³ + CC     (cobertura em 0.0–1.0)
```

Gate duro: **CRAP > 60 falha o build**. Consequência prática do teto por cobertura:

| Cobertura da função | CC máximo com CRAP ≤ 60 |
|---|---|
| 50% | 18 |
| 60% | 23 |
| 70% | **32** |
| 80% | 44 |
| 90% | 56 |
| 100% | 60 |

Ou seja: no piso de 70%, **CC 33 já reprova**. Escrever função grande obriga a cobri-la quase
inteira. Essa é a intenção do gate — não contorne aumentando o limiar.

Faixas de classificação para relatório: 0–5 excelente, 6–15 aceitável, 16–30 problemático, >30 crítico.

Regras do analisador (`internal/crap` + `scripts/tools/crap`): CC conta `if`, `else if`, `for`,
`range`, `case`, `default`, `&&`, `||`, base 1; closures aninhados não são percorridos; cobertura
atribuída por posição de bloco; perfis com `-coverpkg` são deduplicados mantendo o maior contador.

## 7. Reporting

Toda tarefa escreve `reports/tasks/Txx.json`:

```json
{
  "task": "T04",
  "status": "done",
  "commit": "<sha>",
  "gates": {"build": true, "vet": true, "test": true, "coverage": true, "crap": true},
  "coverage": {"internal/ingest": 0.83},
  "crap": {"max": 41.2, "critical": 0, "attention": 2},
  "artifacts": ["reports/crap-report.json", "reports/bench/arm-c/run-3.json"],
  "notes": "…",
  "deviations": []
}
```

`deviations` não pode ser omitido. Se você desviou do .md da tarefa, registre — desvio silencioso
é pior que desvio.

## 8. O que não fazer

- Não rodar `go test ./...` para cobertura.
- Não instalar dependências fora do `network allowlist` do runner self-hosted.
- Não executar jobs de fork em runner self-hosted persistente.
- Não commitar modelos ONNX nem `.encoderfile` no git (LFS ou release asset, com SHA-256 no manifesto).
- Não usar `time.Now()`, `rand` sem seed, ou iteração de map sem ordenação em código de evidência.
- Não "consertar" o gate CRAP mexendo no limiar, no escopo de exclusão ou no analisador.
