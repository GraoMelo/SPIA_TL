# ADR-001 — Encoderfile como camada de modelo do SEPIA-TL

**Status:** aceito com restrições
**Data:** 2026-08-28
**Contexto:** avaliar `mozilla-ai/encoderfile` como base única para extração de insights,
timeline e detecção de gaps, rodando em Windows 11 e WSL Ubuntu 26.04.

## 1. O que o encoderfile é, de fato

Empacota encoders transformer — opcionalmente com cabeça de classificação — em um único
executável autocontido, usando ONNX Runtime, sem runtime Python e sem chamadas de rede.
Suporta três tipos de modelo: `embedding` (feature extraction), `sequence_classification`
e `token_classification` (NER). Expõe REST, gRPC, CLI de inferência e servidor MCP.
Aceita transforms em Lua para pós-processamento dentro do próprio binário.

Exige modelo exportado em ONNX (`model.onnx` + `tokenizer.json` + `config.json`), com grafo
recebendo `input_ids` e opcionalmente `attention_mask`.

## 2. Onde ele não serve — leia antes de comemorar

**2.1. Não há decoder.** Somente arquiteturas encoder-only: nada de T5, BART ou qualquer
`AutoModelForCausalLM`/`Seq2SeqLM`. Isso mata de saída a ideia de "um modelo que mapeia tudo
que pode ser extraído" no sentido generativo. Não vai resumir documento, não vai resolver data
ambígua por raciocínio, não vai narrar timeline.

Isso é **vantagem** no caso probatório e **limite** no caso analítico. Vantagem: saída
determinística, auditável, sem alucinação e sem superfície de prompt injection a partir de
evidência hostil — e evidência de DFIR é, por definição, conteúdo escrito pelo adversário.
Limite: a camada de "insight" precisa ser composta, não invocada.

**2.2. Windows não tem binário pré-construído.** O README afirma explicitamente que binários
pré-compilados não existem para Windows e aponta para o build a partir da fonte. Pior: os
base binaries publicados para cross-compile cobrem `x86_64-unknown-linux-gnu`,
`aarch64-unknown-linux-gnu`, `x86_64-apple-darwin` e `aarch64-apple-darwin`. **Nenhum alvo
`*-pc-windows-msvc`.** Em Windows 11 nativo seria preciso Rust + protoc, compilar
`encoderfile-runtime` localmente e usar `--base-binary-path` — caminho não exercitado pelo
upstream, com ONNX Runtime no meio.

**2.3. Build exige Python 3.13+ e `optimum` para exportar ONNX.** O "sem Python" vale para
runtime, não para a cadeia de produção do artefato. Sua cadeia de suprimentos ganha um passo.

**2.4. Projeto novo.** ~130 estrelas, 19 issues e 19 PRs abertos, sem releases listadas na
página do repositório. Trate como dependência de superfície, nunca de núcleo.

## 3. Decisão

**Adotar o encoderfile como *provider* de modelo atrás de uma interface, nunca como plataforma.**
Três consequências obrigatórias:

### D1 — Sidecar de processo com contrato versionado

`internal/evidence` define `Embedder` e `Tagger`. Implementações:

| Provider | Transporte | Uso |
|---|---|---|
| `encoderfile` | HTTP `/predict` ou gRPC em loopback | produção Linux/WSL |
| `encoderfile-wsl` | mesmo contrato, `localhost` cruzando a fronteira WSL↔Windows | produção Windows 11 |
| `onnxdirect` | ONNX Runtime em processo auxiliar | fallback se o build Windows falhar |
| `deterministic` | hash → vetor pseudoaleatório com seed fixa | **CI e testes unitários** |

O provider `deterministic` não é enfeite: é o que permite atingir o piso de 70% de cobertura
sem baixar centenas de MB de modelo em CI e sem tornar o teste não-determinístico.

### D2 — Windows fala com o encoderfile por loopback do WSL

Não compile o encoderfile em Windows nativo enquanto o upstream não publicar base binary MSVC.
Em Windows 11, o `.encoderfile` roda dentro do WSL2 e o binário Go nativo chama
`http://localhost:8080`. O harness valida esse forwarding em **T11** e mantém `onnxdirect`
como plano B documentado, não como surpresa em produção.

**Medido em 2026-08-28 (T02):** R1 funciona. `Invoke-WebRequest http://localhost:8080/health`
do PowerShell nativo retornou HTTP 200 (`OK!`) contra o sidecar
`sepia-embed-mini.encoderfile serve --disable-grpc` no WSL2 Ubuntu 26.04.
R2 (build MSVC) não tentado. R3 (`onnxdirect`) permanece plano B, não exercitado.

### D3 — "Insight" é composição, não um modelo

O que foi pedido como "um modelo que mapeia tudo" se implementa em quatro camadas:

```text
1. Determinística  regex/gramáticas: datas, IPs, hashes, CVE-YYYY-NNNN, caminhos,
                   chaves de registro, GUIDs, e-mails, carteiras, extensões, notas de resgate
2. NER (token_classification)   entidades fora do alcance de regex: pessoas, organizações,
                   produtos, apelidos de grupo, nomes de máquina citados em prosa
3. Zero-shot (sequence_classification com modelo NLI)   rotula tipo de documento e tipo de
                   evento sem treinar: "isto é relatório de incidente?", "isto descreve exfiltração?"
4. Embedding       similaridade, deduplicação semântica, clustering de evidência, recall vago
```

Nenhuma camada precisa de decoder. Todas cabem em encoderfiles. Por isso a decisão é "aceito
com restrições" e não "rejeitado": o encoderfile cobre o que o pipeline *deve* fazer e nada do
que ele *não deve* fazer.

## 4. Miniaturização — o que efetivamente rodar

Objetivo é throughput de ingestão, não posição em ranking de benchmark.

| Papel | Modelo base | Params | Dim | Alvo em CPU |
|---|---|---|---|---|
| Embedding rápido (fila quente) | `sentence-transformers/all-MiniLM-L6-v2` | 22M | 384 | > 2.000 chunks/s |
| Embedding multilíngue PT/EN + termos técnicos | `BAAI/bge-m3` (denso) ou `multilingual-e5-small` | 560M / 118M | 1024 / 384 | > 200 chunks/s |
| NER forense | `dslim/bert-base-NER` + fine-tune no corpus DFIR | 110M | — | > 300 chunks/s |
| Classificador de tipo de evento | DistilBERT fine-tuned, 12–20 classes | 66M | — | > 500 chunks/s |

Técnicas de redução, por retorno sobre esforço:

1. **Quantização dinâmica INT8** no export ONNX — tipicamente 3–4× menor e 2–3× mais rápido em
   CPU, com perda pequena em recuperação.
2. **Matryoshka / truncamento de dimensão** — há cookbook oficial de Matryoshka embeddings.
   Truncar 1024→256 corta 4× o índice e o custo de distância. Meça `recall@10` antes de aceitar.
3. **Sequence length 256 em vez de 512** — chunking estrutural já produz chunks curtos; não pague
   atenção quadrática por padding.
4. **Distilação para 6 camadas** só se 1–3 não bastarem: custo alto e ganho já parcialmente
   capturado pelo MiniLM.

Critério de aceite de qualquer miniaturização: `recall@10` no golden set de **T10** não pode cair
mais que **3 pontos percentuais** contra o modelo full-precision de referência, e a latência p95
tem que cair pelo menos **40%**. Se um dos dois falhar, a miniaturização é rejeitada.

## 5. O que NÃO delegar ao modelo

Detecção de gap — "o que o atacante apagou", "o que o ransomware fez" — **não é problema de NLP**.
É diferença de conjuntos entre o que o sistema afirma ter existido e o que a coleta contém:
`$MFT`/`$UsnJrnl`, journal ext4, Prefetch, Registry, LNK, jumplists, Shellbags, histórico de
navegador, EVTX 1102/4660/4663, Sysmon 23/26. O modelo entra depois, para ligar "o arquivo ausente
`relatorio_final.xlsx`" à entidade "Projeto Aurora" citada em prosa. Inverter essa ordem produz
um sistema que adivinha com confiança — exatamente o que um laudo não pode fazer.

## 6. Consequências

- `internal/evidence` não importa nada de ML: só interfaces e tipos.
- Todo `.encoderfile` é artefato versionado por SHA-256 e registrado no manifesto do bundle.
  Saída de modelo sem `model_id` + `model_sha256` não é evidência.
- Se o upstream publicar base binary Windows, T11 troca `encoderfile-wsl` por `encoderfile` sem
  tocar em nenhuma outra tarefa. Essa reversibilidade é o teste de que a decisão foi bem tomada.
