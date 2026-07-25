# CLI, build e empacotamento

## Comandos atuais

O frontend e construido de `./cmd/sepia-cli`. Sua usage efetiva e:

```text
sepia-cli inspect|status --workspace DIR [--json]
sepia-cli validate|inventory --bundle CASE.tar.zst [--sha256 HEX] [--sidecar FILE] [--trust-dir DIR] [--json]
sepia-cli analyze --bundle CASE.tar.zst --workspace DIR [--sha256 HEX] [--sidecar FILE] [--trust-dir DIR] [--json] [--progress-jsonl]
sepia-cli analyze-operation --manifest operation.json [--workspace DIR] [--trust-dir DIR] [--json] [--progress-jsonl]
sepia-cli search --workspace DIR [--query TEXT] [--offset N] [--limit 1..1000] [--json]
sepia-cli export --workspace DIR [--output DIR] [--json]
sepia-cli recover --workspace DIR [--dry-run=true|false] [--json]
sepia-cli resume --workspace DIR [--execute] [--bundle FILE] [--sha256 HEX] [--sidecar FILE] [--trust-dir DIR] [--json]
```

Codigos de saida: `0` sucesso, `1` erro operacional, `2` uso invalido e `130` interrupcao. `resume` inspeciona estado e roda recovery dry-run; `--execute` reentra no pipeline usando os inputs persistidos em `operation.json`, com overrides opcionais. `inventory` executa a mesma validacao integral antes de imprimir o inventario. A flag `--sidecar` e o sidecar SHA-256 externo do bundle.

## Operacoes multi-bundle

`analyze-operation` valida estritamente o schema `sepia-operation-manifest-v1`, resolve paths relativos ao diretorio do manifesto e cria children independentes em `WORKSPACE/hosts/`. `max_parallel_hosts` limita workers; cancelamento de contexto chega a cada `app.Analyze`. Com `continue_on_error=false`, a primeira falha cancela o agendamento e os children em voo em limites seguros. Com `true`, hosts validos sao consolidados e o estado final e `COMPLETE_WITH_ERRORS`.

O workspace da operacao contem `manifest.snapshot.json`, `operation-state.json`, `status.jsonl`, `summary.json` e geracoes imutaveis em `global/generations/<input-hash>/`. Uma nova execucao reutiliza children `COMPLETE`, chama a retomada reentrante do core para estados recuperaveis e valida uma geracao global existente antes de reutiliza-la. A consolidacao preserva `event_id`, atribui o `operation_id` global, ordena a timeline e reexecuta regras, episodios, insights e `export.WriteAll`; cobertura e erros dos children sao agregados.

Limitacoes: `app.Analyze` nao aceita override de host. Assim, `host_hint` aparece como alias no `summary.json`, enquanto `host_id` e `event_id` originais sao preservados. `verification=full` executa a validacao integral disponivel no core; `allow_salvage` nao torna recuperavel um formato que o intake rejeita. `encoder_mode=selected_only` usa o fallback deterministico quando nenhum encoder externo foi configurado fora do manifesto.

## Desenvolvimento

```sh
go test ./...
go build ./...
go vet ./...
```

`scripts/test.*` executa testes e vet. Com `SEPIA_E2E_BUNDLE`, invoca `go run ./cmd/sepia-cli validate --json`, usa trust temporario se necessario e imprime o resultado. Ele nao extrai, move, copia ou modifica o corpus.

## Windows e Linux

```powershell
./scripts/build.ps1 -Target check
./scripts/build.ps1 -Target windows
./scripts/build.ps1 -Target linux
```

```sh
./scripts/build.sh check
./scripts/build.sh windows
./scripts/build.sh linux
```

`check` compila todos os pacotes atuais. Os targets `windows`/`linux` produzem o CLI de `./cmd/sepia-cli` com `CGO_ENABLED=0`.

## Fyne

Fyne consta em `go.mod`; a GUI esta em `internal/ui` e o entrypoint em `cmd/sepia`. Use `go build -tags fyne ./cmd/sepia` ou `scripts/build.* fyne` no sistema nativo. O target sem tag e apenas uma mensagem informativa. Builds Fyne normalmente exigem CGO, compilador C e headers OpenGL; cross-compilation nao equivale ao fluxo `CGO_ENABLED=0` do CLI.

Neste checkout, o build com a tag pode ainda falhar se `go.sum` nao contiver as entradas transitivas de Fyne. A correcao e o mantenedor executar `go mod tidy` em uma mudanca de dependencias revisada; os scripts nao alteram `go.mod`/`go.sum` automaticamente.

## Pacotes de distribuicao

`scripts/package.*` executa testes, compila o CLI e cria um arquivo `.zip` no Windows ou `.tar.gz` no POSIX contendo binario, `README.md`, `docs/`, `schemas/` e `rules/`. Nenhum bundle, `testdata` externo, workspace, trust store ou objeto e incluido. O pacote padrao e CLI; distribua a GUI separadamente com as bibliotecas nativas exigidas pelo Fyne.
