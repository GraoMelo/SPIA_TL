# Portabilidade Windows 11 ↔ WSL Ubuntu 26.04

Toda diferença entre os dois alvos vira código em `internal/platform` ou decisão
documentada aqui. Surpresa em campo é bug.

CI: `.github/workflows/unit-tests.yml` já tem matriz `ubuntu-latest` +
`windows-latest` no job `test` (T00). Este documento não altera o workflow.

## Matriz de diferenças

| Área | Windows 11 | WSL2 Ubuntu 26.04 | Tratamento |
|---|---|---|---|
| Separador de path | `\` | `/` | `NormPath` na fronteira: `/`, sem `\\?\`, sem trailing slash (exceto `/` e `C:/`) |
| Path longo | limite 260 sem `\\?\` | sem limite prático | `LongPath` prefixa `\\?\` (ou `\\?\UNC\`) quando o path nativo tem **> 240** chars e é absoluto |
| Case | NTFS geralmente insensível | sensível | `EqualPath(a, b, caseSensitive)` — flag **explícita**, nunca inferida do SO |
| Arquivo bloqueado | comum (AV, indexador) | raro | `OpenShared` usa `FILE_SHARE_READ\|WRITE\|DELETE`; sharing violation → `ErrLocked` |
| Symlink / junction / reparse | vários tipos | symlink e bind mount | `IsReparse`; `WalkSorted` não desce em reparse; ciclo via `SameFile` nos ancestrais |
| Fim de linha | CRLF | LF | `.gitattributes`; `git diff --check` só tolera CRLF |
| Cobertura em subdiretório | `-coverprofile=reports/x.out` pode não gravar | funciona | gerar na raiz (`cover-$PID.out`), mover depois |
| PowerShell quoting | `"-coverprofile=$covFile"`, `-run 'A\|B'` | n/a | scripts separados (`*.ps1` / `*.sh`), sem script “universal” |
| I/O entre mundos | `\\wsl$\...` lento | `/mnt/c/...` **muito** lento | corpus sempre no FS nativo do lado que executa |
| Loopback | acessa serviços do WSL2 via `localhost` | acessa Windows via IP do host | `LoopbackRoute()` reporta a rota; health em `EncoderfileHealthURL()` |
| Relógio | pode divergir após suspensão | idem | `evidence.Clock` injetável; `TruncateMTime` para segundo UTC antes de hash/comparação |
| Docker | Docker Desktop com backend WSL2 | nativo | arm B mede o custo dessa camada |
| Encoderfile | **sem base binary** | nativo | ADR-001 D2: sidecar no WSL + loopback (`localhost (windows→wsl2)`) |

## Decisões

1. **IDs e `SourcePath` usam `NormPath`.** Separador de SO não entra em `chunk_id` / `doc_id` / `gap_id`.
2. **`SameFile`:** Unix = `dev+inode` (`syscall.Stat_t`); Windows = `os.SameFile` (volume + FileID).
3. **`mtime`:** NTFS 100ns, ext4 1ns, FAT 2s. Truncar para o segundo UTC (`TruncateMTime`) antes de comparar ou hashear. Sem isso a paridade de `chunks.jsonl` não fecha.
4. **Walk:** `WalkSorted` ordena nomes por bytes UTF-8 (não locale) e não segue reparse. `filepath.WalkDir` lexical do stdlib não é a fonte de verdade do ingest.
5. **Corpus mini:** ingerir no FS nativo de cada lado. Hash de `chunks.jsonl` ordenado por `chunk_id` deve ser idêntico; divergência é bug de determinismo, não “diferença de plataforma”.
6. **Encoderfile no Windows:** não compilar runtime MSVC enquanto o upstream não publicar base binary. Health check usa `SEPIA_ENCODERFILE_URL` (default `http://127.0.0.1:8080/health`) e a rota reportada por `LoopbackRoute()`.
7. **Race no Windows:** o job `test` da matriz não usa `-race` sem gcc (já documentado em T00 / `scripts/gate.ps1`).
8. **Verificação:** `scripts/verify-portability.{sh,ps1}` faz build `windows` e `linux` (`CGO_ENABLED=0`), o teste de paridade, health do encoderfile pela rota configurada, e o smoke do arm C. Exit ≠ 0 imprime `FAIL: <item>` em uma linha.

## Como verificar

```powershell
go test -count=1 ./internal/platform
.\scripts\verify-portability.ps1
```

```sh
go test -count=1 ./internal/platform
sh ./scripts/verify-portability.sh
```
