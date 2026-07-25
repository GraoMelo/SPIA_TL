# Arquitetura Go efetiva

Este documento descreve o codigo presente, e nao a arquitetura aspiracional.

Os frontends sao `cmd/sepia-cli`, com comandos operacionais e saida JSON opcional, e `cmd/sepia`, cuja GUI real e compilada somente com `-tags fyne`. A GUI chama os mesmos pacotes `internal/app` e `internal/operation` e oferece intake, validacao, execucao single/multi-bundle, timeline, insights, export, health e retomada.

## Fluxo principal

`internal/app.Analyze` coordena um bundle por workspace:

1. `bundle.Validate` faz duas passagens sequenciais no TAR+Zstandard, valida metadados, assinatura e todos os payloads declarados como coletados.
2. `workspace.Create` grava `operation.json`; `controller.Open` adquire lock exclusivo e mantem o journal de estados.
3. O inventario validado recebe candidatos de parser por caminho.
4. Apenas artefatos coletados e roteados sao materializados no object store por SHA-256.
5. Parsers geram eventos brutos; `normalize.Event` produz `sepia-event-v1`; `timeline.Sort` ordena.
6. `rules.Evaluate` aplica regras deterministas compiladas.
7. O estagio `ENCODING` usa fallback deterministico ou um encoder externo hash-pinned quando configurado.
8. `correlation.Episodes` e `insight.Build` produzem agregados rastreaveis.
9. `export.WriteAll` grava JSON/JSONL/CSV/HTML atomicos e calcula hashes.

Fragmentos de inventario, eventos, decisoes, episodios e insights sao escritos por `receipt.Writer`. Cada fragmento JSONL imutavel recebe nome contendo seu SHA-256 e um receipt separado.

## Pacotes e responsabilidades

| Pacote | Responsabilidade efetiva |
|---|---|
| `internal/bundle` | Intake, canonicalizacao JSON, verificacao Ed25519, inventario e object store |
| `internal/trust` | Trust store TOFU local e append-only por `key_id` |
| `internal/workspace` | Layout, metadados, IDs estaveis e lock exclusivo |
| `internal/controller` | Maquina de estados e journal JSONL sincronizado |
| `internal/inventory` | Roteamento por caminho/assinatura e inventario de diretorios |
| `internal/parser` | Parsers Linux e Journald, mais parsers Windows binarios basicos e textuais/exportados |
| `internal/normalize`, `timeline` | Evento canonico e ordenacao determinista |
| `internal/rules`, `filter` | Regras compiladas e primitivas de filtro |
| `internal/correlation`, `insight` | Episodios e insights derivados |
| `internal/receipt` | Commit de fragmentos e auditoria/recuperacao |
| `internal/export`, `search` | Exportacoes locais e busca |
| `internal/adapter` | Subprocessos JSONL com limites e timeout |
| `internal/encoder`, `yara` | Gateways opcionais, hash-pinned, integrados a `app.Analyze` |
| `internal/operation` | Coordenacao multi-bundle concorrente, retomada de children e consolidacao global imutavel |

## Propriedades operacionais

- Nao ha banco, servidor, Docker ou Python.
- O processamento do bundle e streaming; metadados selecionados podem ocupar memoria ate os limites configurados.
- Escritas importantes usam temporario, `fsync` e rename/link; o journal usa append seguido de `Sync`.
- IDs da operacao e job derivam dos primeiros 16 caracteres do SHA-256 do bundle. Reanalises do mesmo bundle geram os mesmos IDs, mas `created_at_utc` muda.
- O host usado pelo pipeline e o `bundle_id`; se vazio, usa `operation_id`. Isso pode sobrescrever o `host_id` do inventario.
- Cada child processa um bundle sequencialmente; operacoes multi-bundle limitam workers com `max_parallel_hosts`.
- Markers de estagio ligados ao hash dos inputs permitem retomada reentrante sem sobrescrever fragmentos confirmados.

## Estados do job

Fluxo feliz: `CREATED -> PREFLIGHT -> VALIDATING -> INVENTORY -> PARSING -> NORMALIZING -> FILTERING -> ENCODING -> CORRELATING -> EXPORTING -> COMPLETE`.

Estados laterais: `PAUSED`, `CANCELLED_SAFE`, `FAILED_RECOVERABLE`, `FAILED_FATAL` e `QUARANTINED`. Cancelamento ocorre em checkpoints seguros; uma nova chamada a `app.Analyze` no mesmo workspace retoma estados recuperaveis depois de validar os inputs persistidos.
