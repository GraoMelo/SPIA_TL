# T02 — Prova de viabilidade do encoderfile nos dois alvos

| Campo | Valor |
|---|---|
| Fase | 1 |
| Paralelizável | sim (com T01, T11) |
| Agente | builder |
| Depende de | T00 |
| Bloqueia | T03, T07, T08 |

## Objetivo

Sair do "parece que dá" para números. Provar que um encoderfile de embedding e um de NER
sobem, respondem e sustentam throughput em WSL Ubuntu 26.04, e determinar o caminho real de
Windows 11 — sabendo de antemão que **não existe base binary pré-construído para Windows** e
que os alvos publicados são apenas linux-gnu (x86_64/aarch64) e darwin (x86_64/aarch64).

## Escopo

**Dentro:** build dos encoderfiles, cliente Go, medição, decisão Windows.
**Fora:** fine-tuning (T03), integração no pipeline (T04).

## Passos

### 1. Toolchain (WSL Ubuntu 26.04)

```bash
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh
curl -LsSf https://astral.sh/uv/install.sh | sh
sudo apt-get install -y protobuf-compiler
git clone https://github.com/mozilla-ai/encoderfile.git && cd encoderfile
cargo build --bin encoderfile --release
```

Registre em `reports/encoderfile-env.json`: versão do rustc, cargo, protoc, commit do
encoderfile, tempo de build, tamanho do binário.

### 2. Exportar e empacotar dois modelos

```bash
uv pip install "optimum[onnx]"

optimum-cli export onnx --model sentence-transformers/all-MiniLM-L6-v2 \
  --task feature-extraction ./models/embedder

optimum-cli export onnx --model dslim/bert-base-NER \
  --task token-classification ./models/ner
```

`configs/embedder.yml`:

```yaml
encoderfile:
  name: sepia-embed-mini
  version: "0.1.0"
  path: ./models/embedder
  model_type: embedding
  output_path: ./build/sepia-embed-mini.encoderfile
  transform: "return lp_normalize(output)"
```

`configs/ner.yml` idêntico com `model_type: token_classification` e sem transform.

```bash
./target/release/encoderfile build -f configs/embedder.yml
./target/release/encoderfile build -f configs/ner.yml
```

Registre SHA-256 e tamanho de cada `.encoderfile`. **Não commitar os binários no git.**

### 3. Subir e medir

```bash
./build/sepia-embed-mini.encoderfile serve            # HTTP 8080, gRPC 50051
./build/sepia-embed-mini.encoderfile serve --disable-grpc --port 8080
```

Medir com `cmd/sepia-bench embed-probe`:

| Métrica | Como |
|---|---|
| Latência p50/p95/p99 por batch | batches de 1, 8, 32, 64, 128 textos de 256 tokens |
| `chunks_per_sec` máximo | varredura de batch size até saturar |
| Escala com `GOMAXPROCS`/threads ONNX | 1, 2, 4, 8 |
| RSS estável | após 100k inferências |
| Dimensão e norma do vetor | confirmar 384 e norma L2 ≈ 1 com o transform Lua |
| Cold start | do exec até a primeira resposta 200 |

Meta mínima para seguir: **> 800 chunks/s** para o MiniLM em CPU de 8 núcleos com batch 64.
Abaixo disso, a fila quente do pipeline não fecha e o arm C vira favorito por padrão.

### 4. Windows 11 — decidir, não improvisar

Testar as três rotas e reportar a que funciona:

| Rota | Comando | Resultado esperado |
|---|---|---|
| R1 — sidecar no WSL, cliente Go no Windows | `curl http://localhost:8080/predict` do PowerShell | funciona via forwarding de localhost do WSL2 |
| R2 — build nativo do runtime no Windows | `cargo build -p encoderfile-runtime --release` + `--base-binary-path` | provável falha ou instabilidade do ORT; documentar exatamente onde quebra |
| R3 — `onnxdirect` | processo auxiliar com ONNX Runtime | fallback |

Se R1 funcionar, ela é a rota oficial (ADR-001 D2). Se falhar, `netsh interface portproxy` é
contorno documentado, não solução. **Não** deixe a decisão implícita no código.

### 5. Cliente Go

`internal/modelclient/encoderfile.go` implementando `evidence.Embedder` e `evidence.Tagger`:

```go
type Config struct {
    BaseURL     string        // http://localhost:8080
    Timeout     time.Duration // default 30s
    MaxBatch    int           // default 64
    Retries     int           // default 2, backoff exponencial com jitter
    ModelID     string
    ModelSHA256 string
}
```

Requisitos:
- Batching automático: chamada com 1.000 textos vira N requisições de `MaxBatch`, concorrência
  limitada por semáforo configurável, ordem de saída **igual** à de entrada.
- Erro parcial de batch falha o batch inteiro; não retorne vetores parciais.
- `normalize: true` no payload quando o transform Lua não estiver presente.
- Health check em `Open()`: se o sidecar não responder, erro claro citando a rota R1/R2/R3.
- Testes com `httptest.Server` cobrindo: 200 feliz, 500, timeout, resposta com dimensão errada,
  resposta com menos itens que a entrada, corpo malformado, 429.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestEncoderfileBatchOrderPreserved` | 500 textos, ordem de saída |
| `TestEncoderfileDimMismatchFails` | servidor devolve 512 dims quando espera 384 |
| `TestEncoderfileShortResponseFails` | 10 entradas, 9 saídas |
| `TestEncoderfileRetryOn5xx` | 2 falhas + sucesso |
| `TestEncoderfileNoRetryOn4xx` | 400 não deve retentar |
| `TestEncoderfileTimeoutRespectsContext` | cancelamento propaga |
| `TestEncoderfileHealthCheckMessage` | mensagem cita a rota configurada |

Todos com `httptest`, zero rede real, zero modelo baixado. O teste de integração real fica
atrás de `//go:build integration` e não conta para o gate.

## DoD

- [ ] `reports/encoderfile-viability.json` com todas as métricas de §3
- [ ] Rota Windows decidida e escrita em `docs/ADR-001-encoderfile.md` §3 D2
- [ ] `internal/modelclient` com cobertura ≥ 85%, CRAP máx ≤ 20
- [ ] SHA-256 dos dois `.encoderfile` registrados
- [ ] Se `chunks_per_sec` < 800: registrar como risco em `reports/tasks/T02.json` e notificar T03
