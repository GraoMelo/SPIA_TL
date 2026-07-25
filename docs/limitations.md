# Implementado e limitacoes

| Area | Estado efetivo |
|---|---|
| Bundle | Um `.tar.zst` Octopus Core v1 ou diretorio Hammer v1.0 por analise |
| Assinatura | Core v1 exige Ed25519; Hammer e aceito somente como legado `UNTRUSTED`; TOFU e opcional via `trust-dir` |
| CLI | `inspect`, `validate`, `inventory`, `analyze`, `analyze-operation`, `status`, `search`, `export`, `recover` e `resume --execute` |
| GUI | Fyne com build tag `fyne`; sem a tag, launcher apenas informativo; build depende de checksums Fyne completos em `go.sum` e toolchain nativa |
| Linux parsers | Syslog/auth text/history/passwd/group/pacman/systemd/UTMP |
| Journald | Leitor Go para objetos ENTRY/DATA, modo compact e Zstandard; perdas viram `partial_entries` |
| Windows artifacts | EVTX e Prefetch binarios basicos; Registry `.reg`, PowerShell, browser, MFT, Amcache e Shimcache textuais/exportados |
| Regras | Cinco regras Linux compiladas; arquivos declarativos nao sao carregados |
| Encoder | Gateway opcional conectado a `app.Analyze`, somente para eventos selecionados |
| YARA | Gateway seletivo conectado a `app.Analyze`, somente para objetos candidatos |
| Retomada | Markers e receipts hashados reutilizam estagios completos; `resume --execute` reentra com inputs persistidos sem duplicar IDs |
| Paralelismo | Um bundle por child; `analyze-operation` executa children concorrentes e consolida uma geracao global imutavel |
| Cobertura | Warnings e estados por componente; sem score agregado |
| Export | JSONL, JSON, CSV e HTML local com hashes e receipts; sem assinatura assimetrica de export |
| Schemas | Contratos documentais Draft 2020-12; runtime Go nao os aplica |

Os exemplos em `rules/` descrevem uma futura camada declarativa. Alterar esses arquivos nao muda deteccoes executadas hoje.

EVTX ainda nao decodifica BinXML completo. Prefetch extrai apenas header e metadados, sem MAM comprimido. Browser SQLite, Amcache hive e Shimcache binario exigem adaptadores adicionais. Em operacoes multi-bundle, `host_hint` e alias e nao substitui o `host_id` original; `allow_salvage` nao recupera formatos rejeitados pelo intake.
