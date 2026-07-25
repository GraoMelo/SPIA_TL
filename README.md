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
