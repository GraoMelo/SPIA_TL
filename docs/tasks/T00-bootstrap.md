# T00 — Bootstrap do harness e do esqueleto de pacotes

| Campo | Valor |
|---|---|
| Fase | 0 |
| Paralelizável | não |
| Agente | builder |
| Depende de | — |
| Bloqueia | todas |

## Objetivo

Deixar o repositório em estado onde qualquer outra tarefa pode ser executada sem decisão de
infraestrutura: pacotes criados, gates funcionando, relatórios sendo escritos, e ambos os
alvos (Windows 11 e WSL Ubuntu 26.04) compilando e testando.

## Escopo

**Dentro:** criação de diretórios e arquivos de esqueleto, scripts de gate, atualização do
workflow de CI, `reports/coverage-floor.json` inicial.
**Fora:** qualquer lógica de ingestão, índice, timeline ou modelo. Nenhum `TODO` que compile
falso-positivo: use interfaces vazias com testes de contrato, não stubs que retornam `nil`.

## Entregáveis

```text
internal/evidence/{types.go,interfaces.go,ids.go,clock.go}   + *_test.go
internal/ingest/doc.go                                       (só package + doc comment)
internal/timeline/doc.go
internal/gapdetect/doc.go
internal/index/{store.go,registry.go}                        + *_test.go
internal/index/{lance,qdrant,native}/doc.go
internal/modelclient/{provider.go,deterministic.go}          + *_test.go
cmd/sepia-bench/main.go                                      (só flag parsing + exit 0)
scripts/gate.ps1  scripts/gate.sh                            (roda os 8 gates em ordem)
reports/coverage-floor.json
reports/tasks/.gitkeep
docs/tasks/*.md                                              (cópia deste harness)
```

## Especificação detalhada

### 1. `internal/evidence/ids.go`

Implementar exatamente as fórmulas de `docs/CONTRACTS.md` §1. Funções puras, sem I/O:

```go
func DocID(fileSHA256 []byte) string
func ContentID(normalizedText string) string
func ChunkID(docID string, page, ordinal int) string   // ordinal em %04d
func EventID(chunkID, ruleID, eventType string, start time.Time) string
func GapID(kind, subject string) string
func NormalizeText(s string) string                    // NFC, CRLF→LF, colapso, trim
```

`NormalizeText` **não** faz lowercase. Teste com: texto vazio, só CRLF, NFD vs NFC do mesmo
caractere acentuado, tabs misturados com espaços, string com U+00A0.

### 2. `internal/evidence/clock.go`

```go
type Clock interface{ Now() time.Time }
type SystemClock struct{}
type FixedClock struct{ T time.Time }
```

Um teste garante que nenhum arquivo em `internal/{ingest,timeline,gapdetect,index}` contém a
string `time.Now()` — varredura via `go/ast` sobre o pacote, não grep. Esse teste é o que
mantém o determinismo vivo depois que você esquecer a regra.

### 3. `internal/index/registry.go`

Registro por nome com `map[string]func() Store`, iterado **sempre ordenado**:

```go
func Register(name string, f func() Store)
func Get(name string) (Store, error)
func Names() []string   // ordenado
```

Teste: registrar fora de ordem, verificar `Names()` ordenado; registrar duplicado deve entrar
em pânico no init (erro de programação, não de runtime).

### 4. `scripts/gate.sh` / `gate.ps1`

Executa, abortando no primeiro erro, e escreve `reports/tasks/$TASK.json`:

```text
go build ./...
go vet ./...
go test -count=1 ./cmd/... ./internal/...
go test -count=1 -race ./internal/...
scripts/coverage.sh   (piso + catraca)
scripts/crap.sh 60.0
git diff --check
```

No PowerShell, o perfil de cobertura é gerado na **raiz** com nome contendo o PID e movido para
`reports/` depois:

```powershell
$covFile = "cover-$PID.out"
go test "-coverprofile=$covFile" -covermode=count ./cmd/... ./internal/...
Move-Item -Force $covFile "reports/$covFile"
```

### 5. `reports/coverage-floor.json`

Semente com o estado atual medido, não com valores desejados:

```json
{
  "schema": 1,
  "packages": {
    "github.com/armorking/sepia/internal/app": 1.0,
    "github.com/armorking/sepia/internal/inventory": 1.0,
    "github.com/armorking/sepia/internal/rules": 1.0,
    "github.com/armorking/sepia/internal/bundle": 1.0
  },
  "default_new_package": 0.70
}
```

### 6. CI

`.github/workflows/unit-tests.yml` ganha matriz `[ubuntu-latest, windows-latest]` no job `test`.
O job `crap` continua único (Linux) executando `sh ./scripts/crap.sh 60.0` com upload de artefato.
O job `test` no Windows **não** usa `-race` se isso não estiver disponível no runner; documente
a decisão em vez de silenciá-la.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestDocIDHexLowercase` | hex minúsculo, 64 chars |
| `TestChunkIDOrdinalPadding` | `abc:3:0007`, ordenação lexicográfica correta até 9999 |
| `TestNormalizeTextIdempotent` | `N(N(x)) == N(x)` para 20 entradas de tabela |
| `TestNormalizeTextNFC` | NFD e NFC do mesmo texto colapsam no mesmo `ContentID` |
| `TestEventIDStable` | mesma entrada ⇒ mesmo ID em 1.000 iterações |
| `TestNoTimeNowInEvidencePackages` | varredura AST |
| `TestRegistryNamesSorted` | ordenação |
| `TestRegistryDuplicatePanics` | pânico no registro duplicado |
| `TestDeterministicEmbedderStable` | mesmo texto ⇒ mesmo vetor; norma L2 == 1 |

## Comandos de verificação

```bash
go build ./... && go vet ./... && go test -count=1 ./cmd/... ./internal/... && sh scripts/gate.sh T00
```

```powershell
go build ./...; go vet ./...; .\scripts\gate.ps1 -Task T00
```

## DoD

- [ ] Todos os pacotes acima existem e compilam em Windows e WSL
- [ ] Cobertura de `internal/evidence` ≥ 90% (é código puro; 70% aqui seria preguiça)
- [ ] `scripts/gate.{sh,ps1}` executam os 8 gates e falham corretamente quando injetado erro
- [ ] `reports/tasks/T00.json` escrito, `deviations` preenchido
- [ ] Nenhum pacote pré-existente regrediu de cobertura

## Armadilhas

- `filepath.Separator` vaza para dentro de IDs se `SourcePath` não for normalizado para `/`.
  Normalize na fronteira de entrada, uma vez, e teste com um path Windows literal.
- `go vet` reclama de `%w` mal usado em `fmt.Errorf` encadeado; resolva, não silencie.
