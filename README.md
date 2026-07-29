# Sepia Rust

Rust implementation of the local Sepia DFIR pipeline. It preserves the Go
project's core operational invariants: case bundles are read-only, workspaces
are separate, artifact inventory is deterministic, and durable output uses
atomic writes with SHA-256 receipts.

## Available vertical slice

```text
sepia validate --bundle CASE.tar.zst --json
sepia inventory --bundle CASE.tar.zst --json
sepia analyze --bundle CASE.tar.zst --workspace OUTPUT_DIRECTORY --json
sepia analyze-operation --manifest OPS.json --workspace OUTPUT_DIRECTORY --json
sepia status --workspace OUTPUT_DIRECTORY/SEPIA_WORKSPACE_<operation-id> --json
sepia search --workspace OUTPUT_DIRECTORY/SEPIA_WORKSPACE_<op> --query ssh
sepia-gui        # Slint window (Analyze / Browse / Search)
```

`analyze` validates the archive, routes and parses supported text artifacts
(syslog-style auth, cron, shell history, generic text), normalizes and sorts
events, runs deterministic rules, derives episodes through time-based
correlation, projects them into insights, and writes JSONL/JSON/CSV/HTML
exports. Unsupported and binary artifacts remain explicitly unparsed rather
than being silently interpreted.

## Development

```text
cargo xtask check                 # cargo fmt --check + cargo clippy -D warnings
cargo xtask test                  # cargo test --workspace
cargo xtask build --release       # cargo build --release -p sepia-cli
cargo xtask sample-bundle --out /tmp/sample.tar.zst
cargo xtask e2e --bundle /tmp/sample.tar.zst --workspace /tmp/ws
```

The Rust toolchain needs native build tools because `zstd` is linked into the
binary. On Windows GNU, install MinGW's `dlltool.exe`; on Windows MSVC, install
the Visual C++ Build Tools and use the MSVC Rust toolchain.

## Code Health — CRAP analysis

The `sepia-crap` crate implements the
[CRAP (Change Risk Anti-Patterns)](https://www.slideshare.net/leep3/crap-metric)
score, which combines cyclomatic complexity (CC) with test coverage:

```
CRAP = CC² × (1 − coverage/100)³ + CC
```

| CRAP    | Status     | Action                              |
|---------|------------|------------------------------------|
| < 30    | Acceptable | None                               |
| 30–60   | Attention  | Monitor, consider improvements     |
| > 60    | Critical   | Refactor or add test coverage      |

The CI workflow `Rust CI` runs the `CRAP analysis` job on every push and
pull-request.  It fails the build when a function enters the *critical*
bucket.

Run it locally after a coverage build:

```bash
cargo llvm-cov --workspace --lcov --output-path coverage.lcov --no-report
cargo run -p sepia-crap -- ci \
    --src crates/ \
    --cov coverage.lcov \
    --md reports/crap/report.md \
    --csv reports/crap/data.csv \
    --fail-on-critical --max 60
```

The most recent Markdown report is `reports/crap/report.md`; raw data lives in
`reports/crap/data.csv`.  Both are uploaded as the `crap-report` CI artifact.

`xtask e2e` writes a synthetic `.tar.zst` bundle if none is provided, runs the
full analyze pipeline against it, and checks that the workspace contains events,
episodes, and exports.

## Release workflow

Tag-driven; see [RELEASE.md](RELEASE.md). The `.github/workflows/ci.yml`
job matrix runs fmt + clippy + test on Linux & Windows, enforces 100% line
coverage through `cargo-llvm-cov`, and runs the full E2E sample through the
pipeline. `.github/workflows/release.yml` cross-compiles the `sepia` CLI for
Linux, Windows, and macOS on a `v*` tag and publishes the artifacts.
# Implementação Go

# Sepia

Sepia e um nucleo Go local para validar bundles Octopus Core v1 e Hammer v1.0, materializar objetos verificados, produzir eventos deterministas, aplicar regras internas, correlacionar episodios e exportar resultados rastreaveis. O bundle de entrada e aberto somente para leitura; toda saida vai para um workspace separado. Operacoes multi-bundle executam workspaces filhos concorrentes e geram uma visao global imutavel.

O repositorio inclui `sepia-cli` e uma GUI Fyne selecionada pela build tag `fyne`. Sem a tag, `cmd/sepia` gera apenas um launcher informativo, nao a GUI.

## Inicio rapido

Requisitos: Go 1.24.6 ou compativel e, para os wrappers POSIX, `sh`. Nao sao usados Docker ou Python.

```sh
make test
make build
make package
```

No PowerShell:

```powershell
./scripts/test.ps1
./scripts/build.ps1
./scripts/package.ps1
```

O teste E2E e opt-in e nunca copia o corpus:

```sh
SEPIA_E2E_BUNDLE=/evidence/case.tar.zst make e2e
```

```powershell
$env:SEPIA_E2E_BUNDLE = 'D:\evidence\case.tar.zst'
./scripts/test.ps1 -E2EOnly
```

Opcionalmente defina `SEPIA_E2E_SHA256` com 64 digitos hexadecimais e `SEPIA_E2E_TRUST_DIR` para um trust store persistente. Sem o segundo, o harness usa um trust store temporario e o resultado esperado na primeira observacao e `tofu_new`.

## Documentacao

- [Arquitetura efetiva](docs/architecture.md)
- [Contrato Octopus Core v1](docs/octopus-core-v1.md)
- [Integridade, confianca e cobertura](docs/assurance.md)
- [Workspace e recuperacao](docs/workspace.md)
- [CLI e builds](docs/cli.md)
- [Threat model](docs/threat-model.md)
- [Schemas](schemas/README.md)
- [Regras de exemplo](rules/README.md)

## Limites importantes

- Somente arquivos `.tar.zst` com uma unica raiz TAR sao aceitos.
- A analise via `internal/app` exige assinatura Ed25519 valida.
- Journald binario moderno e lido em Go; entradas nao decodificadas geram cobertura `partial_entries` explicita.
- Artefatos Windows possuem parsers defensivos para EVTX/Prefetch basicos e formatos textuais/exportados; formatos nativos complexos continuam explicitamente limitados.
- Analises interrompidas podem ser retomadas por markers e receipts hashados com `resume --execute`.
- Encoder e YARA sao gateways opcionais conectados ao comando `analyze` por flags e hashes obrigatorios.
- Diretorios Octopus Hammer v1.0 sao aceitos, mas permanecem `UNTRUSTED` por nao possuirem assinatura ou hashes por artefato.
- As regras em `rules/` sao exemplos declarativos; o motor atual usa regras compiladas em Go.
- Nao coloque bundles, objetos, workspaces ou outras evidencias neste repositorio.

Consulte `docs/limitations.md` para a matriz completa entre implementado e planejado.

## Cobertura de testes

```text
total:    (statements)    100.0%
```

Execute `scripts/coverage.ps1` (PowerShell) ou `scripts/coverage.sh` (POSIX)
para gerar `coverage.html` com o relatorio interativo. A cobertura minima
exigida e 100%, configurada via `SEPIA_COVERAGE_MIN`. Execute `go test -count=1 ./...`
para rodar todos os testes. Consulte `docs/testing.md` para detalhes.
