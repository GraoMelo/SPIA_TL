# T11 — Portabilidade Windows 11 ↔ WSL Ubuntu 26.04

| Campo | Valor |
|---|---|
| Fase | 1 (e verificação contínua) |
| Paralelizável | sim (com T01, T02) |
| Agente | builder |
| Depende de | T00 |
| Bloqueia | T14 |

## Objetivo

Garantir que "funciona nos dois" seja verificado por teste, não por otimismo. Toda diferença
entre os dois ambientes vira ou código, ou documentação — nunca surpresa em campo.

## Matriz de diferenças a tratar

| Área | Windows 11 | WSL2 Ubuntu 26.04 | Tratamento |
|---|---|---|---|
| Separador de path | `\` | `/` | `normPath` na fronteira, um único ponto |
| Path longo | limite 260 sem `\\?\` | sem limite prático | prefixo automático > 240 chars |
| Case | NTFS geralmente insensível | sensível | flag explícita, nunca inferida do SO |
| Arquivo bloqueado | comum (AV, indexador) | raro | `FILE_SHARE_*`, marcar `locked` e seguir |
| Symlink / junction / reparse point | vários tipos | symlink e bind mount | não seguir por padrão; detectar ciclo |
| Fim de linha | CRLF | LF | `.gitattributes`; `git diff --check` só tolera CRLF |
| Cobertura em subdiretório | `-coverprofile=reports/x.out` pode não gravar | funciona | gerar na raiz, mover depois |
| PowerShell quoting | `"-coverprofile=$covFile"`, `-run 'A\|B'` | n/a | scripts separados, não um script "universal" |
| I/O entre mundos | `\\wsl$\...` lento | `/mnt/c/...` **muito** lento | corpus sempre no FS nativo do lado que executa |
| Loopback | acessa serviços do WSL2 via `localhost` | acessa Windows via IP do host | health check reporta a rota usada |
| Relógio | pode divergir após suspensão do host | idem | `Clock` injetável; nunca comparar mtime entre mundos sem tolerância |
| Docker | Docker Desktop com backend WSL2 | nativo | arm B mede o custo dessa camada |
| Encoderfile | **sem base binary** | nativo | ADR-001 D2: sidecar no WSL + loopback |

## Entregáveis

```text
internal/platform/{path.go,path_windows.go,path_unix.go,fs.go,*_test.go}
scripts/verify-portability.{sh,ps1}
docs/portability.md
.github/workflows/unit-tests.yml   # matriz ubuntu + windows
```

## Especificação

### 1. `internal/platform`

```go
func NormPath(p string) string            // → separador "/", sem \\?\, sem trailing slash
func LongPath(p string) string            // windows: prefixa \\?\ quando necessário
func SameFile(a, b os.FileInfo) bool      // dev+inode | volume+FileID
func OpenShared(path string) (*os.File, error)  // FILE_SHARE_* no windows
func IsReparse(fi os.FileInfo) bool
```

Build tags separando `_windows.go` e `_unix.go`, com **a mesma tabela de testes** rodando nos
dois (casos não aplicáveis fazem `t.Skip` com motivo explícito, nunca silencioso).

### 2. Teste de paridade de ingestão

O teste que mais vale: ingerir `corpus-mini` em Windows e em WSL e comparar os artefatos.

```bash
sepia ingest --corpus corpus-mini --out out-linux  && sha256sum out-linux/chunks.jsonl
```
```powershell
sepia ingest --corpus corpus-mini --out out-win ; Get-FileHash out-win\chunks.jsonl
```

`chunks.jsonl` ordenado por `chunk_id` deve ter **hash idêntico** nos dois SOs. Qualquer
divergência é bug de determinismo, não "diferença de plataforma". As causas prováveis, em ordem:
separador de path vazando para o ID, ordenação dependente de locale, CRLF no texto do chunk,
`mtime` com resolução diferente, e ordem de `filepath.WalkDir` diferindo.

Sobre `mtime`: NTFS tem resolução de 100ns, ext4 de 1ns, e FAT de 2s. Trunque para o
segundo antes de qualquer comparação ou hash — ou aceite que a paridade nunca vai fechar.

### 3. `verify-portability`

Script que roda: build para os dois alvos, o teste de paridade, o health check do encoderfile
pela rota configurada, e o teste de máquina limpa do arm C. Sai não-zero e diz **qual** item
falhou, em uma linha.

### 4. CI

Matriz `[ubuntu-latest, windows-latest]` no job `test`. O runner self-hosted Linux
(`self-hosted, linux, x64`) permanece para os jobs pesados de benchmark, com as restrições já
documentadas: workspace limpo após cada job, sem credenciais de produção, e **nunca** executando
jobs de forks não confiáveis — `go test` e `go build` de um fork executam código arbitrário.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestNormPathTable` | 30 casos, incluindo UNC, `\\?\`, drive relativo `C:foo` |
| `TestLongPathWindows` | > 260 chars |
| `TestSameFileHardlink` | dois paths, um arquivo |
| `TestOpenSharedLockedFile` | windows |
| `TestReparseNotFollowed` | junction |
| `TestIngestParityHash` | integration, roda nos dois SOs no CI |
| `TestMTimeTruncatedToSecond` | resolução |
| `TestWalkOrderStable` | ordenação explícita, não a do SO |

## DoD

- [ ] CI verde em `ubuntu-latest` **e** `windows-latest`
- [ ] Hash de `chunks.jsonl` idêntico nos dois SOs para `corpus-mini`
- [ ] `docs/portability.md` com a matriz preenchida e as decisões tomadas
- [ ] Cobertura de `internal/platform` ≥ 85%
