# T03 — Miniaturizar os modelos e provar que a perda é aceitável

| Campo | Valor |
|---|---|
| Fase | 2 |
| Paralelizável | sim (com T04) |
| Agente | builder + benchmarker |
| Depende de | T02 |
| Bloqueia | T10 (comparação final) |

## Objetivo

Produzir o conjunto mínimo de encoderfiles que sustenta o pipeline, medindo **sempre** o par
(velocidade, recall). Miniaturização sem medição de recall é degradação com etapas extras.

## Modelos-alvo

| Papel | Base | Saída | Uso no pipeline |
|---|---|---|---|
| `sepia-embed-mini` | all-MiniLM-L6-v2 | 384d | fila quente: logs, txt, md, csv, json |
| `sepia-embed-multi` | bge-m3 denso ou multilingual-e5-small | 1024d/384d | fila estrutural: PT/EN, termos técnicos |
| `sepia-ner` | dslim/bert-base-NER (+ fine-tune) | entidades | extração de atores/organizações |
| `sepia-doctype` | DistilBERT fine-tuned | 12–20 rótulos | roteamento de documento e tipo de evento |

## Etapas

### 1. Baseline de referência

Antes de otimizar, congele o baseline: full precision, dimensão cheia, seq len 512.
Meça `recall@10` e `MRR@10` no golden set de 200 pares (T10 §4) e latência p95. Grave em
`reports/models/baseline.json`. **Todo número posterior é comparado contra este arquivo.**

### 2. Quantização INT8

```bash
optimum-cli export onnx --model <id> --task feature-extraction --quantize avx512_vnni ./models/x-int8
```

Meça: tamanho do `.encoderfile`, p95, `chunks_per_sec`, `recall@10`.
Aceite: **recall@10 ≥ baseline − 3 pp** e **p95 ≤ 60% do baseline**. Fora disso, rejeitar.

### 3. Truncamento Matryoshka

Só para modelos treinados com objetivo Matryoshka. Testar 1024 → 512 → 256 → 128,
re-normalizando L2 após o corte (o transform Lua `lp_normalize` faz isso no binário).
Curva de `recall@10` vs dimensão em `reports/models/matryoshka.csv`.
Escolher a menor dimensão dentro dos 3 pp. Registre também o efeito no tamanho do índice —
é o ganho que paga a operação inteira.

### 4. Sequence length

Ir de 512 para 256 e medir a fração de chunks truncados no `corpus-b`. Se > 5% dos chunks
truncam, o chunker é que está errado (T04), não o modelo. Não compense aumentando seq len.

### 5. Fine-tune do NER forense (opcional, só se justificado)

Rodar `sepia-ner` genérico no `corpus-b`, amostrar 200 chunks e medir precisão/recall manual
das entidades relevantes (host, usuário, grupo de ameaça, produto, organização). Se precisão
< 0,80 nas classes que importam, fine-tune com dataset anotado mínimo (2.000 sentenças).
Anotação segue esquema BIO, guardada em `datasets/ner-dfir/` com hash e licença explícita.

Contra-argumento a considerar antes de fazer: entidades forenses de alto valor (IP, hash, CVE,
caminho, chave de registro) são **melhor capturadas por regex** do que por NER, com precisão de
1,0 e custo zero. O fine-tune só se justifica para entidades em prosa livre. Se o `corpus-b` for
majoritariamente log estruturado, **pule esta etapa** e registre a decisão.

### 6. Transform Lua

Colocar normalização e pós-processamento **dentro** do binário, não no Go:

```yaml
transform: "return lp_normalize(output)"
```

Para NER, um transform de softmax + agregação BIO reduz tráfego e código Go. Trade-off honesto:
lógica em Lua dentro do binário é menos testável pelo gate de cobertura Go. Regra: só entra em
Lua o que for aritmético e sem ramificação. Agregação de spans com regras de negócio fica em Go,
onde é coberta e medida.

## Entregáveis

```text
configs/{embed-mini,embed-multi,ner,doctype}.yml
reports/models/baseline.json
reports/models/quantization.json
reports/models/matryoshka.csv
reports/models/decision.md            # qual configuração vai para produção e por quê
internal/modelclient/registry.go      # model_id → dim, sha256, tipo, endpoint
```

`registry.go` é código Go coberto por testes: mapa ordenado, validação de que `dim` bate com o
que o servidor reporta no health check, erro claro quando o `model_sha256` do artefato em disco
diverge do registrado.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestModelRegistryDimMatchesRuntime` | mismatch declarado vs reportado ⇒ erro |
| `TestModelRegistrySHAMismatchFails` | artefato trocado ⇒ recusa de abrir |
| `TestModelRegistryNamesSorted` | determinismo |
| `TestMatryoshkaTruncateRenormalizes` | corte + norma L2 == 1 |

## DoD

- [ ] `reports/models/decision.md` nomeia a configuração vencedora com números, não adjetivos
- [ ] Nenhuma configuração aceita viola o critério de 3 pp de recall
- [ ] Todo `.encoderfile` de produção tem SHA-256 no registry e no manifesto do bundle
- [ ] Cobertura de `internal/modelclient` ≥ 85%
