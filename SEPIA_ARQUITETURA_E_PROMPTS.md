# SÉPIA
## Arquitetura técnica, limites operacionais e prompts de implementação

**Versão do documento:** 0.1
**Objetivo:** projetar um aplicativo DFIR portátil que recebe Case Bundles do Octopus, constrói timelines determinísticas, aplica filtros locais, envia apenas eventos selecionados ao Encoderfile, produz insights rastreáveis e exporta resultados em JSON, JSONL, CSV e gráficos.

---

# 1. Visão do produto

O Sépia é o módulo de análise da suíte:

```text
Needlefish
  -> define missão, risco e escopo

Octopus
  -> coleta, preserva e verifica evidências
  -> produz Case Bundle

Sépia
  -> valida o Case Bundle
  -> extrai eventos
  -> normaliza timestamps
  -> filtra ruído
  -> aplica regras
  -> usa Encoderfile em eventos selecionados
  -> correlaciona episódios
  -> apresenta timeline e insights
  -> exporta resultados
```

O Sépia deve funcionar no notebook ou workstation do analista sem exigir banco de dados, Docker, Python, Elasticsearch, PostgreSQL, servidor web permanente ou instalação de dependências externas.

O binário pode ser grande. A prioridade é confiabilidade operacional, portabilidade, recuperação após falhas e preservação da rastreabilidade.

---

# 2. Princípios obrigatórios

## 2.1 A timeline base é determinística

O Encoderfile não cria a cronologia original. A timeline nasce de:

- parsers de artefatos;
- timestamps preservados;
- regras de normalização;
- relacionamentos verificáveis;
- referências diretas aos payloads do Case Bundle.

A IA apenas classifica, extrai entidades, calcula similaridade e ajuda a priorizar.

## 2.2 O Case Bundle nunca é alterado

O bundle é aberto em modo somente leitura.

O Sépia produz um workspace separado:

```text
SEPIA_WORKSPACE_<case-id>/
```

Nenhum arquivo de origem deve ser corrigido, renomeado, recompactado ou sobrescrito.

## 2.3 Nenhum banco central obrigatório

O Sépia não depende de um arquivo de banco único.

O estado é dividido em fragmentos:

```text
hosts/<host-id>/events-000001.jsonl
hosts/<host-id>/events-000002.jsonl
hosts/<host-id>/events-000003.jsonl
```

A perda de um fragmento não invalida toda a operação.

## 2.4 Processamento retomável

Após cada etapa importante, o Sépia grava um receipt:

```json
{
  "job_id": "SEP-JOB-000031",
  "host_id": "HOST-009",
  "stage": "normalize",
  "status": "complete",
  "input_hash": "...",
  "output_hash": "...",
  "records_written": 150000,
  "completed_at_utc": "..."
}
```

## 2.5 Falha do modelo não pode derrubar a análise

O Encoderfile roda isolado do Core.

Se o modelo falhar:

- a timeline determinística permanece válida;
- o Sépia registra a falha;
- o lote pode ser reenviado;
- o relatório informa que o enriquecimento semântico ficou incompleto.

## 2.6 Evidência e inferência são separadas

Cada insight deve manter:

- IDs dos eventos usados;
- hashes dos inputs;
- regras determinísticas acionadas;
- modelo usado;
- hash do modelo;
- confiança;
- versão do Sépia;
- observação do analista.

---

# 3. Arquitetura geral

```text
+---------------------------------------------------------+
|                      SÉPIA GUI                          |
| Intake | Validação | Timeline | Filtros | Insights     |
| Hosts  | Cobertura | Gráficos | Exportação | Logs      |
+-----------------------------+---------------------------+
                              |
+-----------------------------v---------------------------+
|                    SÉPIA CONTROLLER                     |
| Job scheduler | Checkpoints | Cancelamento | Retomada   |
+-----------------------------+---------------------------+
                              |
+-----------------------------v---------------------------+
|                       SÉPIA CORE                        |
|                                                         |
|  1. Bundle Intake                                       |
|  2. Integrity Validator                                 |
|  3. Artifact Inventory                                  |
|  4. Parser Router                                       |
|  5. Event Normalizer                                    |
|  6. Filter Engine                                       |
|  7. Rule Engine                                         |
|  8. Encoder Gateway                                     |
|  9. Correlation Engine                                  |
| 10. Insight Engine                                      |
| 11. Export Engine                                       |
+-----------------------------+---------------------------+
                              |
+-----------------------------v---------------------------+
|                  WORKSPACE FRAGMENTADO                  |
| JSONL | receipts | indexes | summaries | exports       |
+---------------------------------------------------------+
```

---

# 4. Escolha tecnológica

## 4.1 Linguagem principal

**Rust** é a recomendação para o Core e para a GUI.

Motivos:

- integração natural com bibliotecas de busca e análise;
- bom controle de memória;
- binários portáteis;
- segurança de memória;
- facilidade para execução concorrente;
- possibilidade de produzir um único executável.

## 4.2 GUI

**Recomendação principal: Slint em Rust.**

Motivos:

- interface nativa;
- não exige navegador;
- não exige Node.js;
- não exige runtime web;
- integração direta com Rust;
- adequada para aplicativo portátil.

Alternativa de continuidade visual:

- manter Fyne em Go;
- executar `sepia-core` em Rust como processo filho;
- comunicar por JSONL.

A alternativa Fyne reduz mudança de stack em relação ao Needlefish e ao Octopus, mas cria dois runtimes e dois binários internos.

Para um produto novo, a arquitetura preferida é:

```text
sepia.exe
  GUI Slint
  Core Rust
  CLI Rust
```

## 4.3 Componentes incorporáveis

### DataFusion

Uso:

- filtros tabulares;
- agregações;
- janelas temporais;
- estatísticas;
- raridade;
- correlação por host, usuário e período.

Ele é incorporado como biblioteca. Não existe banco instalado.

### Tantivy

Uso:

- índice textual;
- keywords;
- frases;
- busca BM25;
- filtros por data;
- filtros por IP;
- consultas incrementais.

Também é incorporado como biblioteca. Não existe servidor de busca.

### YARA-X

Uso:

- payloads suspeitos;
- scripts;
- executáveis;
- arquivos recém-criados;
- arquivos apontados por eventos relevantes.

Não deve analisar todos os arquivos por padrão.

### Encoderfile

Uso:

- classificação;
- token classification;
- NER;
- embeddings;
- similaridade semântica.

Deve rodar como processo isolado, local e temporário.

## 4.4 Componentes opcionais por adaptador

```text
adapters/
  hayabusa/
  chainsaw/
  plaso/
  suzaku/
  custom/
```

Esses componentes nunca devem ser obrigatórios para abrir um caso.

---

# 5. Modos de distribuição

## 5.1 Pacote portátil recomendado

```text
sepia/
  sepia.exe
  sepia-encoder.encoderfile
  rules/
  adapters/
  models/
  licenses/
```

Vantagens:

- fácil substituir modelo;
- fácil atualizar regras;
- falha do encoder não derruba o Core;
- artefatos têm hashes separados;
- diagnóstico mais simples.

## 5.2 Arquivo único

```text
sepia-portable.exe
```

O executável carrega recursos internos e extrai componentes para um diretório temporário controlado.

Fluxo:

```text
sepia-portable.exe
  -> cria staging temporário
  -> extrai encoder e regras
  -> verifica SHA-256
  -> executa
  -> preserva logs
  -> remove temporários quando seguro
```

O usuário recebe um arquivo, mas internamente o isolamento entre processos é mantido.

---

# 6. Entrada do Sépia

## 6.1 Formatos suportados

MVP:

- diretório de Case Bundle;
- arquivo `.tar.zst`;
- conjunto de bundles;
- diretório contendo múltiplos bundles;
- lista de bundles em um manifesto de operação.

Futuro:

- `.zip`;
- `.tar.gz`;
- AFF4;
- exportações de ferramentas externas;
- timelines já normalizadas.

## 6.2 Manifesto de operação

Quando houver dezenas ou centenas de computadores:

```json
{
  "operation_id": "SEP-OP-2026-001",
  "bundles": [
    {
      "bundle_id": "OCT-HOST-001",
      "path": "cases/host-001.tar.zst",
      "expected_sha256": "...",
      "host_hint": "HOST-001"
    }
  ],
  "policy": {
    "verification": "full",
    "allow_salvage": false,
    "max_parallel_hosts": 2,
    "encoder_mode": "selected_only"
  }
}
```

---

# 7. Validação do Case Bundle

## 7.1 Níveis de validação

### Nível 0: preflight

Verifica:

- arquivo existe;
- tamanho;
- extensão;
- espaço livre;
- legibilidade;
- formato reconhecido;
- duplicidade de bundle;
- hash externo, quando fornecido.

### Nível 1: estrutura

Verifica:

- manifesto;
- receipt;
- sidecars;
- schema;
- caminhos declarados;
- versão do produtor;
- case ID;
- host ID;
- assinatura disponível.

### Nível 2: integridade criptográfica

Verifica:

- assinatura Ed25519;
- hash do manifesto;
- hashes dos índices;
- hash do pacote;
- sidecars.

### Nível 3: payload completo

Verifica:

- existência;
- tamanho;
- SHA-256;
- contenção de caminhos;
- entradas duplicadas;
- colisões case-sensitive;
- links;
- tipos especiais;
- total de bytes e arquivos.

O modo padrão para investigação deve ser Nível 3.

## 7.2 Bundle corrompido

Estados possíveis:

```text
VERIFIED
PARTIAL_VERIFIED
CORRUPTED
UNTRUSTED
UNSUPPORTED
QUARANTINED
```

Comportamento padrão:

- `CORRUPTED`: não processar automaticamente;
- `UNTRUSTED`: permitir inventário, mas não timeline oficial;
- `PARTIAL_VERIFIED`: processar somente payloads verificados;
- `QUARANTINED`: impedir adaptadores e Encoderfile.

## 7.3 Salvage mode

Salvage é uma decisão explícita do analista.

Todo resultado deve carregar:

```json
{
  "evidence_state": "salvaged",
  "bundle_state": "corrupted",
  "verified_payload": true,
  "warning": "Result derived from partially verified evidence"
}
```

A GUI deve manter uma faixa vermelha permanente.

## 7.4 Colisão case-sensitive

Nunca extrair diretamente nomes Linux para filesystem case-insensitive.

Estratégias:

1. Ler `tar.zst` por streaming.
2. Criar staging content-addressed.
3. Usar IDs internos em vez do path original.
4. Preservar o path original apenas como metadata.

Exemplo:

```text
workspace/objects/25/2529a8649bef...
```

Metadata:

```json
{
  "object_id": "2529a8649bef...",
  "original_path": "usr/include/linux/netfilter/xt_CONNMARK.h",
  "source_bundle": "OCT-001"
}
```

## 7.5 Proteção contra arquivos hostis

Aplicar limites antes da extração:

- quantidade máxima de entradas;
- tamanho descompactado máximo;
- taxa de expansão máxima;
- profundidade de diretório;
- path length;
- links absolutos;
- `../`;
- symlink escape;
- hardlink escape;
- device;
- socket;
- FIFO;
- sparse file;
- arquivo especial;
- múltiplas entradas com o mesmo destino normalizado.

---

# 8. Inventário de artefatos

O inventário é feito antes dos parsers.

Saída:

```json
{
  "artifact_id": "SEP-ART-000001",
  "bundle_id": "OCT-HOST-001",
  "host_id": "HOST-001",
  "original_path": "/var/log/auth.log",
  "media_type": "text/plain",
  "size": 450129,
  "sha256": "...",
  "parser_candidates": [
    "linux_auth",
    "generic_log"
  ],
  "verification_state": "verified"
}
```

O inventário permite:

- estimar tempo;
- selecionar parsers;
- evitar ler o mesmo arquivo várias vezes;
- detectar formatos duplicados;
- calcular cobertura;
- mostrar ao analista o que será processado.

---

# 9. Router de parsers

## 9.1 Parsers internos do MVP

Linux:

- journald exportado;
- syslog;
- auth.log;
- sudo;
- shell history;
- cron;
- systemd;
- services;
- package managers;
- metadados de arquivos;
- browser history SQLite básica;
- SSH logs.

Windows:

- EVTX básico;
- MFT básico;
- Prefetch básico;
- registry exports;
- Amcache;
- Shimcache;
- browser history;
- PowerShell logs.

O MVP não precisa substituir Plaso.

## 9.2 Adaptadores externos

Contrato:

```text
sepia
  -> chama adaptador
  -> fornece diretório somente leitura ou lista de objetos
  -> recebe JSONL normalizado
  -> valida schema
  -> registra versão, hash e comando
```

Manifesto de adaptador:

```json
{
  "adapter_id": "hayabusa",
  "version": "x.y.z",
  "executable": "adapters/hayabusa/hayabusa.exe",
  "input_types": ["windows_evtx"],
  "output_format": "jsonl",
  "timeout_seconds": 3600,
  "memory_limit_mb": 2048
}
```

---

# 10. Schema canônico de evento

```json
{
  "event_id": "SEP-EVT-000000001",
  "operation_id": "SEP-OP-2026-001",
  "bundle_id": "OCT-HOST-001",
  "host_id": "HOST-001",

  "timestamp_utc": "2026-07-24T19:08:12.123456Z",
  "timestamp_original": "2026-07-24 16:08:12 -0300",
  "timezone_original": "America/Sao_Paulo",
  "timestamp_type": "event_created",
  "timestamp_precision": "microsecond",
  "clock_confidence": 0.91,

  "artifact_type": "linux_auth",
  "event_type": "authentication",
  "action": "login_success",
  "outcome": "success",

  "user": "root",
  "process": "sshd",
  "parent_process": null,
  "command_line": null,
  "source_ip": "10.0.0.8",
  "destination_ip": null,
  "file_path": null,

  "description": "Accepted publickey for root from 10.0.0.8",
  "raw_reference": {
    "artifact_id": "SEP-ART-000120",
    "line": 812,
    "offset": 104822
  },

  "source_sha256": "...",
  "parser_id": "sepia-linux-auth",
  "parser_version": "0.1.0",
  "verification_state": "verified",

  "tags": [],
  "rule_matches": [],
  "model_enrichment": null
}
```

---

# 11. Armazenamento sem banco

## 11.1 Fonte durável

JSONL fragmentado:

```text
hosts/HOST-001/events/events-000001.jsonl
hosts/HOST-001/events/events-000002.jsonl
```

Vantagens:

- append-only;
- fácil recuperação;
- fácil inspeção;
- fácil exportação;
- um fragmento corrompido não perde tudo;
- compatível com outras ferramentas.

## 11.2 Índice derivado

Tantivy:

```text
hosts/HOST-001/index/
```

O índice pode ser apagado e reconstruído.

Nunca é fonte primária.

## 11.3 Formato analítico opcional

Parquet pode ser gerado como cache derivado:

```text
hosts/HOST-001/cache/events-000001.parquet
```

Também pode ser apagado e reconstruído.

## 11.4 Gravação atômica

```text
events-000001.jsonl.tmp
  -> write
  -> flush
  -> fsync
  -> SHA-256
  -> rename
  -> receipt
```

---

# 12. Pipeline de filtros

## Gate 1: integridade

Remove do fluxo oficial:

- payload não verificado;
- path inseguro;
- arquivo truncado;
- hash divergente;
- conteúdo fora do Case Bundle.

## Gate 2: escopo

Filtros:

- hosts;
- período;
- usuários;
- artefatos;
- eventos;
- severidade;
- tags;
- origem;
- parser.

## Gate 3: regras determinísticas

Exemplos:

- novo usuário seguido de privilégio;
- serviço criado após download;
- PowerShell após logon remoto;
- cron alterado;
- limpeza de logs;
- execução em diretório temporário;
- sequência create -> execute -> delete.

## Gate 4: estatística e raridade

Calcula:

- frequência por host;
- frequência global;
- usuário raro;
- processo raro;
- destino raro;
- comando raro;
- evento fora do horário;
- explosão de eventos;
- desvio do baseline.

## Gate 5: busca textual

Tantivy aplica:

- keywords;
- frases;
- regex pré-compiladas quando necessário;
- filtros por campo;
- busca por path;
- busca por IP;
- busca por command line.

## Gate 6: payload

YARA-X somente nos objetos selecionados:

- executáveis;
- scripts;
- arquivos temporários;
- arquivos apontados por regras;
- arquivos novos;
- arquivos raros.

## Gate 7: Encoderfile

Somente eventos:

- relevantes;
- raros;
- ambíguos;
- associados a regras;
- associados a payload suspeito;
- dentro da janela do incidente.

---

# 13. Integração com Encoderfile

## 13.1 Modos

Preferência:

```text
sepia.exe
  -> inicia sepia-encoder.encoderfile localmente
  -> usa porta loopback efêmera ou CLI
  -> health check
  -> envia microbatches
  -> recebe classificação
  -> encerra processo
```

Não deve existir serviço permanente.

## 13.2 Papéis de modelo

Modelo A:

- classificação de evento;
- relevância;
- categoria DFIR.

Modelo B:

- NER;
- usuários;
- processos;
- paths;
- IPs;
- domínios;
- hashes.

Modelo C:

- embeddings;
- similaridade;
- clustering.

O MVP pode começar apenas com Modelo A.

## 13.3 Template de entrada

```text
timestamp=2026-07-24T19:08:12Z
host=HOST-001
user=root
artifact=linux_auth
event=authentication
action=login_success
process=sshd
source_ip=10.0.0.8
description="Accepted publickey for root from 10.0.0.8"
rule_matches="remote_root_login"
```

## 13.4 Receipt de inferência

```json
{
  "event_id": "SEP-EVT-000000001",
  "model_id": "sepia-event-classifier",
  "model_sha256": "...",
  "input_sha256": "...",
  "label": "remote_access",
  "confidence": 0.94,
  "inference_ms": 3.8,
  "status": "ok"
}
```

## 13.5 Regras de segurança

- nada é enviado para rede externa;
- bind apenas em `127.0.0.1`;
- porta efêmera;
- token de sessão aleatório;
- timeout por lote;
- limite de memória;
- limite de tamanho por input;
- restart automático limitado;
- hash do modelo verificado;
- logs sem payload sensível completo.

---

# 14. Correlacionador temporal

O correlacionador cria episódios sem alterar eventos.

## 14.1 Chaves

- host;
- usuário;
- processo;
- parent process;
- IP;
- domínio;
- arquivo;
- hash;
- regra;
- janela temporal;
- similaridade semântica.

## 14.2 Exemplo de episódio

```json
{
  "episode_id": "SEP-EPI-000041",
  "title": "Download e persistência em cron",
  "first_seen": "2026-07-24T19:08:12Z",
  "last_seen": "2026-07-24T19:09:03Z",
  "hosts": ["HOST-001"],
  "users": ["root"],
  "event_ids": [
    "SEP-EVT-000120",
    "SEP-EVT-000128",
    "SEP-EVT-000140"
  ],
  "deterministic_score": 0.88,
  "semantic_score": 0.81,
  "rules": [
    "SEP-LINUX-DOWNLOAD-TEMP",
    "SEP-LINUX-CRON-PERSISTENCE"
  ]
}
```

---

# 15. Insight Engine

Um insight não é evidência nova.

Schema:

```json
{
  "insight_id": "SEP-INS-000041",
  "title": "Possível persistência por cron",
  "severity": "medium",
  "confidence": 0.92,
  "status": "needs_analyst_review",
  "episode_ids": ["SEP-EPI-000041"],
  "supporting_events": [
    "SEP-EVT-000120",
    "SEP-EVT-000128"
  ],
  "reason": "Arquivo baixado em diretório temporário e referenciado por entrada cron em 51 segundos.",
  "sources": {
    "deterministic_rules": [
      "SEP-LINUX-DOWNLOAD-TEMP",
      "SEP-LINUX-CRON-PERSISTENCE"
    ],
    "model_id": "sepia-event-classifier",
    "model_sha256": "..."
  },
  "analyst": {
    "verdict": null,
    "note": null
  }
}
```

---

# 16. GUI

## 16.1 Tela inicial

Funções:

- abrir bundle;
- abrir diretório com bundles;
- importar manifesto de operação;
- mostrar espaço livre;
- escolher workspace;
- escolher perfil de análise.

Perfis:

```text
Quick Triage
Standard DFIR
Deep Timeline
Custom
```

## 16.2 Tela de validação

Tabela:

```text
Bundle | Host | Estado | Assinatura | Payloads | Avisos
```

Ações:

- verificar tudo;
- verificar selecionados;
- mover para quarentena;
- abrir detalhes;
- permitir salvage;
- excluir da operação.

## 16.3 Tela de planejamento

Mostra:

- quantidade de bundles;
- artefatos;
- bytes comprimidos;
- bytes estimados;
- parsers;
- adaptadores;
- tempo estimado;
- espaço necessário;
- memória alvo;
- número de workers.

## 16.4 Tela de execução

Mostra:

- host atual;
- estágio;
- registros;
- bytes;
- eventos por segundo;
- erros;
- fila;
- Encoderfile;
- espaço;
- memória;
- cancelamento seguro;
- pausar;
- retomar.

## 16.5 Timeline

Recursos:

- zoom temporal;
- filtro por host;
- filtro por usuário;
- filtro por processo;
- filtro por artefato;
- busca textual;
- agrupamento em episódios;
- raw reference;
- abrir origem;
- marcar evento;
- criar nota;
- exportar seleção.

## 16.6 Insights

Tabela:

```text
Severidade | Confiança | Host | Período | Título | Estado
```

Ações:

- confirmar;
- rejeitar;
- marcar inconclusivo;
- adicionar nota;
- abrir eventos;
- exportar JSON;
- criar gráfico.

## 16.7 Gráficos

MVP:

- eventos por tempo;
- eventos por host;
- top usuários;
- top processos;
- top IPs;
- distribuição de artefatos;
- regras acionadas;
- episódios por severidade.

Os gráficos devem ser derivados dos eventos e exportáveis.

Formatos:

- SVG;
- PNG;
- JSON de dados;
- HTML autocontido.

## 16.8 Logs e saúde

Mostrar:

- versão;
- hashes;
- workspace;
- adapters;
- modelo;
- memória;
- CPU;
- disco;
- erros;
- retries;
- receipts;
- arquivos temporários.

---

# 17. Exportações

## 17.1 JSONL completo

```text
timeline.jsonl
```

## 17.2 JSON resumido

```json
{
  "operation_id": "SEP-OP-2026-001",
  "hosts": 42,
  "events": 8400000,
  "episodes": 341,
  "insights": 83,
  "high_severity": 7
}
```

## 17.3 Insights JSON

```text
insights.json
```

## 17.4 CSV

Para Timeline Explorer, Excel e ferramentas legadas.

## 17.5 HTML autocontido

Deve incluir:

- resumo executivo;
- cobertura;
- timeline condensada;
- insights;
- gráficos;
- limitações;
- integridade;
- versões;
- hashes.

## 17.6 Pacote de exportação

```text
SEPIA_EXPORT_<operation-id>/
  summary.json
  timeline.jsonl
  insights.json
  episodes.jsonl
  coverage.json
  errors.jsonl
  charts/
  report.html
  export_receipt.json
```

---

# 18. Workspace

```text
SEPIA_WORKSPACE_<operation-id>/
  operation.json
  state/
    controller.json
    locks/
  bundles/
    OCT-HOST-001/
      validation.json
      inventory.jsonl
      receipts/
  hosts/
    HOST-001/
      events/
      enrichments/
      episodes/
      insights/
      indexes/
      cache/
      receipts/
  global/
    entities/
    episodes/
    insights/
    summaries/
  models/
    receipts/
  adapters/
    receipts/
  exports/
  logs/
  quarantine/
  temp/
```

---

# 19. Limites operacionais estimados

Estes números são metas iniciais de engenharia. Devem ser validados por benchmark.

## 19.1 Perfil mínimo

```text
CPU: 4 cores
RAM: 16 GB
Disco livre: 100 GB
Bundles: 1 a 20 hosts
Eventos normalizados: até 5 milhões
Workers: 1 ou 2
Encoder: somente eventos selecionados
```

## 19.2 Perfil recomendado

```text
CPU: 8 cores
RAM: 32 GB
Disco livre: 500 GB NVMe
Bundles: 20 a 100 hosts
Eventos normalizados: 5 a 30 milhões
Workers: 2 a 4
Encoder: microbatches
```

## 19.3 Perfil elevado

```text
CPU: 16 cores
RAM: 64 GB
Disco livre: 1 TB NVMe
Bundles: 100 a 300 hosts
Eventos normalizados: 30 a 100 milhões
Workers: 4 a 8, limitados por I/O
Processamento segmentado por operação
```

## 19.4 Acima desses limites

Para mais de 300 hosts ou mais de 100 milhões de eventos:

- dividir por grupos;
- dividir por período;
- dividir por unidade organizacional;
- gerar timelines parciais;
- consolidar apenas episódios e insights;
- não criar índice global único;
- não enviar tudo ao Encoderfile.

---

# 20. Planejamento de espaço

Bundles comprimidos podem expandir várias vezes.

Política recomendada:

```text
Modo streaming:
  espaço livre mínimo = 2 x tamanho comprimido + workspace

Modo extração:
  espaço livre mínimo = 5 x tamanho comprimido + 20%
```

O Sépia deve calcular antes de iniciar.

Se o espaço cair abaixo do limite:

- pausar novos hosts;
- concluir fragmento atual;
- gravar receipt;
- mostrar erro recuperável;
- permitir trocar workspace;
- nunca apagar automaticamente evidência.

---

# 21. Limites internos sugeridos

Valores padrão configuráveis:

```text
max_bundle_entries = 5_000_000
max_single_payload_bytes = 1 TB
max_path_length = 4096
max_archive_expansion_ratio = 100
max_parallel_hosts = 2
max_parser_memory_mb = 2048
max_encoder_memory_mb = 2048
event_batch_size = 10_000
jsonl_fragment_records = 250_000
encoder_batch_size = 32
encoder_input_chars = 4096
adapter_timeout_seconds = 3600
```

Nenhum limite deve ser silencioso.

---

# 22. Problemas de integração previsíveis

## 22.1 Manifestos de versões diferentes

Mitigação:

- schema version;
- migradores;
- validação estrita;
- fallback read-only;
- aviso de compatibilidade.

## 22.2 Bundle parcial

Mitigação:

- status explícito;
- processar somente payload verificado;
- separar timeline parcial;
- impedir relatório como íntegro.

## 22.3 Timestamp sem timezone

Mitigação:

- preservar original;
- marcar timezone como desconhecido;
- permitir correção do analista;
- não converter silenciosamente.

## 22.4 Relógios divergentes

Mitigação:

- estimar clock skew;
- registrar confiança;
- manter timestamp original;
- permitir alinhamento por evento de referência.

## 22.5 Arquivo vivo alterado durante coleta

Mitigação:

- carregar metadados de custódia;
- marcar fonte live;
- não tratar ausência como prova;
- mostrar limitação no relatório.

## 22.6 Colisões de path

Mitigação:

- object IDs;
- streaming;
- path original como metadata;
- detecção case-insensitive;
- proibir staging inseguro.

## 22.7 Adaptador travado

Mitigação:

- processo separado;
- timeout;
- memory limit;
- kill tree;
- checkpoint;
- stderr separado;
- retry limitado.

## 22.8 Encoderfile instável

Mitigação:

- circuit breaker;
- health check;
- lote pequeno;
- restart limitado;
- timeline independente;
- fila persistente.

## 22.9 Índice Tantivy corrompido

Mitigação:

- índice é derivado;
- apagar;
- reconstruir a partir de JSONL;
- nunca armazenar informação exclusiva no índice.

## 22.10 Fragmento JSONL incompleto

Mitigação:

- arquivo `.tmp`;
- checksum;
- rename atômico;
- parser tolerante ao último registro incompleto;
- receipt por fragmento.

## 22.11 Memória insuficiente

Mitigação:

- streaming;
- lotes;
- limite de workers;
- backpressure;
- spill controlado;
- não carregar timeline global.

## 22.12 Antivírus e EDR

Mitigação:

- assinatura de código;
- hashes de release;
- SBOM;
- binaries separados;
- logs de execução;
- não extrair executáveis em diretórios suspeitos;
- documentação para allowlisting.

---

# 23. Estados do job

```text
CREATED
PREFLIGHT
VALIDATING
INVENTORY
PARSING
NORMALIZING
FILTERING
ENCODING
CORRELATING
EXPORTING
COMPLETE

PAUSED
CANCELLED_SAFE
FAILED_RECOVERABLE
FAILED_FATAL
QUARANTINED
```

Toda transição deve ser registrada em JSONL.

---

# 24. Testes obrigatórios

## 24.1 Bundle

- bundle válido;
- assinatura inválida;
- hash divergente;
- payload faltando;
- payload truncado;
- path traversal;
- symlink escape;
- colisão case-sensitive;
- milhões de entradas;
- arquivo gigante;
- archive bomb;
- bundle parcial.

## 24.2 Parsers

- timestamp válido;
- timestamp inválido;
- timezone ausente;
- arquivo truncado;
- encoding;
- linhas gigantes;
- artefato desconhecido;
- duplicidade;
- parser crash.

## 24.3 Persistência

- queda durante escrita;
- disco cheio;
- cancelamento;
- reinício;
- fragmento corrompido;
- índice corrompido;
- lock antigo;
- workspace movido.

## 24.4 Encoder

- modelo ausente;
- hash inválido;
- processo não inicia;
- timeout;
- resposta inválida;
- lote parcial;
- memória excedida;
- restart;
- modelo diferente.

## 24.5 GUI

- seleção de centenas de bundles;
- filtro;
- cancelamento;
- retomada;
- warning de corrupção;
- exportação;
- gráficos;
- logs;
- falta de espaço;
- modelo indisponível.

## 24.6 Performance

- 1 host;
- 10 hosts;
- 50 hosts;
- 100 hosts;
- 1 milhão de eventos;
- 10 milhões;
- 50 milhões;
- encoder em 1%, 5% e 20% dos eventos;
- SSD vs HDD;
- cache frio vs quente.

---

# 25. Prompts para implementação

Os prompts abaixo são independentes. Cada etapa deve gerar documentação, testes e receipts.

---

## PROMPT 1 - Criar o workspace e a arquitetura base

```text
Aja como arquiteto principal e engenheiro Rust responsável pelo projeto Sépia, um aplicativo DFIR portátil.

Crie um workspace Rust com:

- sepia-core
- sepia-gui
- sepia-cli
- sepia-schema
- sepia-bundle
- sepia-parser-sdk
- sepia-filter
- sepia-encoder
- sepia-export
- sepia-testkit

Objetivos:

1. Produzir um binário desktop portátil.
2. Não exigir banco de dados, Docker, Python ou serviço permanente.
3. Usar processamento fragmentado, append-only e retomável.
4. Manter o Case Bundle em somente leitura.
5. Separar timeline determinística de enriquecimento por modelo.
6. Criar CLI e GUI sobre o mesmo Core.
7. Não implementar ainda parsers profundos.

Entregas:

- árvore completa;
- Cargo.toml;
- interfaces principais;
- modelo de erros;
- estado do job;
- logging JSONL;
- configuração;
- README;
- ADRs;
- testes de smoke;
- build Windows e Linux.

Não use unwrap em rotas de produção.
Toda gravação deve prever escrita atômica.
```

---

## PROMPT 2 - Implementar Intake e validação de Case Bundle

```text
Implemente o módulo sepia-bundle.

Entradas:

- diretório;
- tar.zst;
- lista de bundles;
- manifesto de operação.

Validações:

- existência;
- tamanho;
- SHA-256 externo;
- zstd stream;
- manifesto;
- receipt;
- assinatura Ed25519;
- hashes;
- payloads;
- tamanho;
- path containment;
- path traversal;
- symlink;
- hardlink;
- device;
- FIFO;
- colisão case-sensitive;
- duplicidade de path.

Requisitos:

- leitura somente;
- suportar streaming;
- não extrair paths Linux diretamente em filesystem case-insensitive;
- usar object IDs content-addressed;
- estados VERIFIED, PARTIAL_VERIFIED, CORRUPTED, UNTRUSTED, UNSUPPORTED e QUARANTINED;
- implementar strict mode e salvage mode;
- gerar validation.json e receipts;
- incluir testes para xt_CONNMARK.h e xt_connmark.h;
- incluir testes com bundle truncado e payload hash mismatch.

Não iniciar parser enquanto o nível de validação exigido não for concluído.
```

---

## PROMPT 3 - Implementar schema e writer fragmentado

```text
Implemente o schema canônico de eventos do Sépia e um writer JSONL fragmentado.

Requisitos:

- EventRecord;
- ArtifactRecord;
- EnrichmentRecord;
- EpisodeRecord;
- InsightRecord;
- ReceiptRecord;
- CoverageRecord.

Writer:

- lotes configuráveis;
- arquivo temporário;
- flush;
- fsync;
- SHA-256;
- rename atômico;
- receipt;
- fragmentos imutáveis;
- recuperação após queda;
- detecção de último fragmento incompleto.

Índices e caches são derivados.
JSONL é a fonte durável.

Inclua testes de queda simulada, disco cheio, cancelamento e retomada.
```

---

## PROMPT 4 - Criar SDK de parsers

```text
Implemente sepia-parser-sdk.

Interface mínima:

- id;
- version;
- supported_artifacts;
- detect;
- estimate;
- parse_stream;
- coverage;
- warnings;
- errors.

O parser deve:

- receber ArtifactRecord verificado;
- produzir EventRecord;
- preservar timestamp original;
- produzir timestamp UTC quando possível;
- registrar timezone;
- registrar raw_reference;
- nunca modificar a origem;
- trabalhar em streaming;
- respeitar cancelamento e memória.

Implemente parsers MVP para:

- syslog;
- auth.log;
- shell history;
- cron;
- systemd text exports.

Inclua fixtures válidas, truncadas, encoding inválido e timezone ausente.
```

---

## PROMPT 5 - Criar sistema de adaptadores externos

```text
Implemente um Adapter Runner seguro para integrar Hayabusa, Chainsaw, Plaso e ferramentas próprias.

Contrato:

- adapter.json;
- executable;
- args template;
- input types;
- output JSONL;
- timeout;
- memory limit;
- version command;
- expected hash.

Segurança:

- subprocesso isolado;
- diretório somente leitura;
- sem acesso de rede por padrão;
- stdout e stderr separados;
- kill tree;
- timeout;
- circuit breaker;
- validação de JSONL;
- receipt com comando, hash e versão;
- nenhuma saída do adaptador pode sobrescrever o workspace principal.

Crie um adaptador mock e testes de timeout, crash, output inválido e output parcial.
```

---

## PROMPT 6 - Implementar filtros

```text
Implemente sepia-filter.

Camadas:

1. integridade;
2. escopo;
3. regras determinísticas;
4. frequência e raridade;
5. busca textual;
6. seleção para payload scan;
7. seleção para Encoderfile.

Use DataFusion incorporado para filtros tabulares e agregações.
Use Tantivy incorporado para busca textual.
Nenhum servidor ou banco deve ser iniciado.

Implemente:

- filtro por host;
- período;
- usuário;
- processo;
- IP;
- event_type;
- artifact_type;
- severity;
- rule;
- verification_state.

Implemente regras de exemplo:

- login root remoto;
- criação de usuário privilegiado;
- download para /tmp;
- persistência por cron;
- limpeza de logs;
- create-execute-delete.

Gere FilterDecision com reason codes.
```

---

## PROMPT 7 - Integrar YARA-X

```text
Integre YARA-X como módulo opcional.

Não escanear todos os payloads por padrão.

Selecionar:

- executáveis;
- scripts;
- arquivos raros;
- arquivos novos;
- objetos apontados por eventos;
- arquivos em paths temporários;
- arquivos acionados por regras.

Requisitos:

- ruleset versionado;
- hash das regras;
- timeout por objeto;
- limite de tamanho;
- receipt;
- resultados associados ao artifact_id;
- falha de YARA não invalida timeline;
- nenhum match altera o payload.

Inclua benchmark e testes de ruleset inválido.
```

---

## PROMPT 8 - Integrar Encoderfile

```text
Implemente sepia-encoder como gateway para um Encoderfile autocontido.

Requisitos:

- verificar SHA-256 do modelo e do binário;
- iniciar processo local temporário;
- health check;
- porta loopback efêmera ou modo CLI suportado;
- token de sessão;
- microbatches;
- timeout;
- limite de memória;
- retry limitado;
- circuit breaker;
- fila persistente;
- receipt por inferência;
- fallback determinístico.

O Encoderfile nunca recebe artefato bruto.

Entrada:

- texto canônico de evento;
- campos selecionados;
- regras;
- YARA matches;
- raridade.

Saída:

- label;
- confidence;
- entities;
- embedding opcional;
- model_id;
- model_hash;
- input_hash.

Falha de modelo não deve impedir exportação da timeline.
```

---

## PROMPT 9 - Implementar correlação e insights

```text
Implemente um correlacionador temporal determinístico.

Relacionamentos:

- mesmo host;
- mesmo usuário;
- mesmo processo;
- parent-child;
- mesmo IP;
- mesmo arquivo;
- mesmo hash;
- mesma regra;
- janela temporal;
- similaridade semântica opcional.

Produza EpisodeRecord.

Implemente Insight Engine que:

- usa regras e episódios;
- referencia eventos;
- não inventa timestamps;
- não cria fatos sem suporte;
- registra confiança;
- registra origem determinística e semântica;
- exige needs_analyst_review por padrão.

Inclua testes em que eventos parecidos não devem ser fundidos.
```

---

## PROMPT 10 - Criar GUI Slint

```text
Crie a GUI do Sépia em Slint.

Telas:

1. Intake.
2. Validação.
3. Planejamento.
4. Execução.
5. Timeline.
6. Insights.
7. Gráficos.
8. Exportação.
9. Logs e saúde.

Requisitos:

- não bloquear UI;
- progresso por host;
- cancelamento seguro;
- pausa;
- retomada;
- warning permanente para salvage;
- busca textual;
- filtros;
- seleção de eventos;
- raw reference;
- abrir origem;
- exportar seleção;
- mostrar cobertura;
- mostrar integridade;
- mostrar memória, disco e fila.

A GUI deve chamar apenas interfaces públicas do Core.
Inclua testes de widgets e estados de erro.
```

---

## PROMPT 11 - Exportação e gráficos

```text
Implemente sepia-export.

Formatos:

- timeline JSONL;
- summary JSON;
- insights JSON;
- episodes JSONL;
- CSV;
- SVG;
- PNG;
- HTML autocontido.

Gráficos MVP:

- eventos por tempo;
- eventos por host;
- top usuários;
- top processos;
- top IPs;
- regras;
- episódios por severidade;
- cobertura por parser.

Toda exportação deve incluir:

- operation_id;
- versões;
- hashes;
- integridade;
- modelo;
- filtros aplicados;
- data UTC;
- receipt SHA-256.

Não embutir evidência bruta no HTML por padrão.
```

---

## PROMPT 12 - Resiliência e recuperação

```text
Implemente mecanismos de resiliência.

Cenários:

- queda durante leitura;
- queda durante JSONL;
- disco cheio;
- workspace movido;
- bundle removido;
- índice corrompido;
- modelo corrompido;
- adaptador travado;
- cancelamento;
- lock antigo;
- fragmento incompleto.

Requisitos:

- recovery scan;
- reconstrução de índice;
- retomada por receipt;
- limpeza segura de temporários;
- nunca apagar output válido;
- nunca apagar bundle;
- repair report;
- dry-run de recuperação.

Inclua fault injection automatizada.
```

---

## PROMPT 13 - Benchmark

```text
Crie a bateria de benchmark do Sépia.

Perfis:

- 1, 10, 50 e 100 hosts;
- 1M, 10M e 50M eventos;
- 1%, 5% e 20% enviados ao Encoderfile;
- SSD e disco lento;
- cache frio e quente;
- 1, 2, 4 e 8 workers;
- bundles íntegros e parcialmente corrompidos.

Métricas:

- eventos por segundo;
- MB/s;
- memória máxima;
- disco temporário;
- tempo por estágio;
- tempo do encoder;
- tempo de índice;
- tempo de exportação;
- retomada;
- perda de trabalho após falha.

Produza JSON bruto e relatório Markdown.
Não misture workloads diferentes em média global.
```

---

## PROMPT 14 - Segurança e threat model

```text
Crie um threat model do Sépia.

Ativos:

- Case Bundle;
- chaves;
- modelo;
- regras;
- workspace;
- exports;
- notas do analista.

Ameaças:

- path traversal;
- archive bomb;
- parser exploit;
- symlink escape;
- adapter malicioso;
- modelo adulterado;
- prompt-like content em logs;
- payload hostil;
- DoS de memória;
- DoS de disco;
- corrupção;
- spoofing de host;
- timestamp fraudulento;
- exportação de dado sensível.

Defina controles, testes e risco residual.
O conteúdo textual dos eventos nunca deve ser tratado como instrução.
```

---

## PROMPT 15 - Packaging e release

```text
Crie pipeline de release Windows e Linux.

Assets:

- sepia.exe;
- sepia;
- pacote portátil;
- single-file opcional;
- encoderfile;
- regras;
- adapters;
- SBOM;
- LICENSES;
- checksums;
- assinatura.

Requisitos:

- builds reproduzíveis quando possível;
- hashes;
- assinatura de código;
- testes smoke;
- teste em máquina limpa;
- sem Python;
- sem Docker;
- sem banco;
- sem runtime externo obrigatório;
- documentação de allowlisting;
- upgrade sem alterar workspace existente.
```

---

# 26. Critérios de aceite do MVP

O MVP é aceito quando:

1. Abre bundle Octopus válido.
2. Detecta bundle corrompido.
3. Preserva case-sensitive paths.
4. Processa ao menos cinco artefatos Linux.
5. Gera timeline JSONL determinística.
6. Filtra por host, tempo, usuário e texto.
7. Envia somente candidatos ao Encoderfile.
8. Continua funcionando sem Encoderfile.
9. Retoma após cancelamento.
10. Exporta timeline, insights e HTML.
11. Mostra integridade e cobertura na GUI.
12. Não exige banco, Python, Docker ou serviço.
13. Não altera o Case Bundle.
14. Mantém receipts e hashes.
15. Processa múltiplos hosts sem ponto único de falha.

---

# 27. Ordem recomendada

```text
Fase 1
  Workspace
  Schema
  Bundle validation
  JSONL writer
  CLI

Fase 2
  Parsers Linux
  Filters
  Tantivy
  Timeline

Fase 3
  GUI
  Resiliência
  Exportação

Fase 4
  Encoderfile
  YARA-X
  Insights
  Gráficos

Fase 5
  Hayabusa
  Chainsaw
  Plaso
  Windows profundo
  Cloud
```

O Encoderfile entra depois da timeline determinística estar sólida.

---

# 28. Decisão final

A arquitetura recomendada é:

```text
Sépia portátil
  Rust
  Slint
  JSONL fragmentado
  DataFusion incorporado
  Tantivy incorporado
  YARA-X opcional
  Encoderfile isolado
  Adaptadores externos opcionais
  Checkpoints
  Escrita atômica
  Exportação JSON e HTML
```

Ela aceita bundles de dezenas ou centenas de computadores sem depender de um banco central e evita que uma falha pequena transforme toda a operação em destroço digital.
