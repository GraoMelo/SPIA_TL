# T14 — Release, CI e empacotamento verificável

| Campo | Valor |
|---|---|
| Fase | 7 |
| Paralelizável | não |
| Agente | builder |
| Depende de | T10, T11, T12, T13 |
| Bloqueia | — |

## Objetivo

Publicar uma release reproduzível que carrega o código, os relatórios de qualidade e os hashes
dos modelos, com CI verde nos dois SOs.

## Estado herdado

Há um commit local à frente de `origin/main` e a versão em `internal/version/version.go` está
como `0.1.0-dev`, sem tags git. A release v0.1.0 foi publicada; os relatórios CRAP correspondem
ao gate PASS atual.

## Sequência

1. **Versionar**

```go
// internal/version/version.go
const Version = "0.2.0"
```

Escolha de número: este ciclo adiciona pipeline de ingestão, timeline, gap detection e três
arms de índice. Isso é `0.2.0`, não `0.1.2` — o patch bump comunicaria a mudança errada para
quem consome o bundle.

2. **Gates completos, nos dois SOs**

```bash
sh scripts/gate.sh T14
```
```powershell
.\scripts\gate.ps1 -Task T14
```

3. **Commit, tag, push**

```bash
git add -A
git commit -m "release: v0.2.0 — pipeline SEPIA-TL, timeline, gap detection, 3 arms de índice"
git tag -a v0.2.0 -m "v0.2.0"
git push origin main --follow-tags
```

`--follow-tags` em vez de `--tags`: envia só as tags anotadas que apontam para commits enviados,
evitando publicar tags de trabalho local.

4. **Validar no CI remoto antes de publicar a release.** Se o CI falhar, a tag já está no remoto —
   por isso a ordem preferida é: push do branch, aguardar CI verde, então push da tag. Nunca as
   duas de uma vez em release que importa.

## Conteúdo da release

| Artefato | Origem |
|---|---|
| `sepia_windows_amd64.exe`, `sepia_linux_amd64` | build reproduzível, `-trimpath`, `-buildvcs=true` |
| `SHA256SUMS` + assinatura | mesma cadeia Ed25519 do bundle |
| `crap-report.{json,csv,md}` | T13 |
| `coverage-floor.json` + resumo de cobertura | T12 |
| `bench/summary.md` | T10 |
| `models.json` | `model_id`, `model_sha256`, dimensão, tipo, licença de cada encoderfile |
| `ADR-001`, `ADR-002` | decisões |

**Não** inclua os `.encoderfile` nem os ONNX na release git: publique como assets separados ou
via LFS, sempre com o SHA-256 registrado em `models.json`. Um modelo sem hash publicado torna
qualquer laudo gerado com ele não reproduzível.

## Build reproduzível

```bash
CGO_ENABLED=0 GOFLAGS=-trimpath go build -ldflags "-s -w -X main.version=0.2.0" ./cmd/sepia
```

Teste: construir duas vezes em ambientes limpos e comparar SHA-256. Divergência aponta para
caminho absoluto embutido, timestamp ou informação de VCS não determinística. Para um projeto
forense, build não reproduzível é um problema de credibilidade, não de conveniência.

## CI

- `unit-tests.yml`: matriz `[ubuntu-latest, windows-latest]`, jobs `test` e `crap`, artefatos.
- `self-hosted-ci.yml`: runner `self-hosted, linux, x64` para jobs pesados — formatação,
  `go vet`, testes com race, cobertura, build Linux; e `release-build` em tags `v*`.
- Restrições do runner self-hosted, mantidas: máquina descartável, Go 1.24.x, usuário sem
  privilégios administrativos, workspace limpo após cada job, sem acesso a credenciais de
  produção ou chaves privadas, e **nenhum job de fork não confiável** — PR de fork executa
  código arbitrário em `go test`/`go build`. Para repositório público, runner efêmero ou
  self-hosted restrito a `push` interno e `workflow_dispatch` autorizado.
- `release.yml` continua responsável pela publicação no GitHub; pode rodar em self-hosted se
  o ambiente tiver `gh` autenticado.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestVersionMatchesTag` | `Version` == tag, roda no CI em push de tag |
| `TestSHA256SUMSCoversAllArtifacts` | nenhum artefato sem hash |
| `TestModelsJSONWellFormed` | todo modelo com id, sha256, dim, licença |
| `TestReproducibleBuild` | integration, dois builds, mesmo hash |

## DoD

- [ ] CI verde em `ubuntu-latest` e `windows-latest`
- [ ] Tag `v0.2.0` publicada após CI verde do branch
- [ ] Todos os artefatos de §"Conteúdo da release" anexados
- [ ] `models.json` completo
- [ ] Build reproduzível verificado
- [ ] `reports/tasks/T14.json` fechando a cadeia de todas as tarefas anteriores
