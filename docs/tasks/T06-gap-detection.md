# T06 — Gap detection: o que falta, e por que sabemos que faltava

| Campo | Valor |
|---|---|
| Fase | 3 |
| Paralelizável | sim (com T05) |
| Agente | builder |
| Depende de | T04 |
| Bloqueia | T10 |

## Objetivo

Responder duas perguntas com evidência, não com inferência de modelo:
**o que o atacante apagou** e **o que o ransomware fez**. A técnica central é diferença de
conjuntos entre o universo *afirmado* e o universo *coletado*.

## Princípio

```text
Universo afirmado  = tudo que alguma fonte diz que existiu
                     (MFT, USN journal, journal ext4, Prefetch, Registry, LNK, jumplists,
                      shellbags, histórico de browser, EVTX, logs de aplicação, manifestos,
                      citações em documentos, anexos referenciados em e-mail)
Universo coletado  = o que efetivamente está na coleta
GAP                = afirmado \ coletado, com testemunhas e motivo
```

Nenhum passo acima requer NLP. O modelo entra **depois**, para ligar o objeto ausente a
entidades e narrativas — nunca para decidir que ele está ausente.

## Taxonomia de gap

| `gap_kind` | Definição | Testemunhas típicas |
|---|---|---|
| `referenced_missing` | path/hash citado em ≥1 fonte, ausente na coleta | documento, log, manifesto |
| `journal_orphan` | entrada de criação/exclusão no journal sem arquivo correspondente | `$UsnJrnl`, ext4 journal |
| `mft_deleted_record` | registro MFT marcado como não alocado | `$MFT` |
| `log_cleared` | limpeza explícita de log | EVTX 1102, `wevtutil cl`, `journalctl --vacuum` |
| `temporal_hole` | ausência de eventos > N em log de cadência conhecida | qualquer log contínuo |
| `sequence_gap` | quebra em numeração sequencial (RecordID, EventRecordID, número de fatura) | EVTX, aplicação |
| `hash_mismatch` | arquivo presente com hash divergente do manifesto/baseline | manifesto Catfish |
| `mass_rename` | renomeação/extensão em massa em janela curta | USN, MFT, mtime clustering |
| `entropy_shift` | arquivo com entropia incompatível com o tipo declarado | magic vs conteúdo |
| `magic_mismatch` | extensão diverge do magic number | conteúdo |
| `shadow_copy_deleted` | remoção de VSS | EVTX, comando `vssadmin` |
| `tool_artifact_absent` | artefato que a execução comprovada de um binário deveria ter deixado | Prefetch vs Amcache |

## Algoritmo — grafo de referências

1. **Coletar afirmações.** Cada parser emite `Assertion{Subject, SubjectKind, Witness, When}`
   onde `Subject` é path normalizado, hash, URL, GUID ou ID de registro.
   Normalização de path para comparação: `/`, remoção de `\\?\`, resolução de variáveis de
   ambiente conhecidas (`%SystemRoot%`, `%USERPROFILE%`), case-fold **apenas** para volumes
   marcados como insensíveis. Guardar sempre a forma original ao lado da normalizada.
2. **Construir o índice de coletados** a partir de `doc_id`, `source_path` e hashes conhecidos.
3. **Diferença** com anti-join, não com N² de comparações. Em 50k arquivos e 2M asserções,
   `map[string][]Assertion` + ordenação é suficiente e cabe em RAM; acima disso, spill para o Store.
4. **Filtro de ruído** — a etapa que define a precisão do sistema:
   - allowlist de paths de sistema fora do escopo da coleta
   - asserções referentes a volumes/hosts não coletados (gap não é gap se você não coletou o disco)
   - arquivos temporários com padrão conhecido (`~$*`, `*.tmp`, `Thumbs.db`)
   - referências dentro de string de código ou documentação, não de execução
5. **Pontuação.** `confidence` sobe com número de testemunhas independentes e com a força da
   fonte (journal > log de aplicação > citação em prosa). Fórmula explícita e testada, não
   heurística improvisada em linha:

```go
func Score(g Gap, w []Witness) float64  // documentada, determinística, com tabela de pesos
```

6. **Correlação com a timeline.** Todo gap ganha `first_seen`/`last_seen` a partir dos eventos
   T05 que citam o sujeito. Um `referenced_missing` cujo último evento é `file_delete` a
   03:14 vira um item de laudo; sem isso, é só um arquivo que faltou.

## Detecção de ransomware — sinais compostos

Nenhum sinal isolado decide. `RansomwareIndicator` combina:

```text
S1  taxa de renomeação em janela deslizante  (USN/MFT)          peso 0.30
S2  extensão nova de alta frequência não conhecida               peso 0.20
S3  entropia média > 7.9 em arquivos de tipo antes compressível  peso 0.20
S4  magic mismatch em massa                                       peso 0.10
S5  nota de resgate por regex/nome de arquivo repetido            peso 0.15
S6  remoção de shadow copies / desativação de backup              peso 0.05
```

Limiar padrão 0.60, configurável, **reportado no laudo junto com o score**. O detector emite
janela temporal (início/fim), volume afetado e amostra de evidência — não um veredito binário.

Cuidado com falso positivo óbvio: um diretório de arquivos já criptografados legitimamente
(backups, cofres, containers) dispara S3 e S4 sozinho. Por isso S1 tem o maior peso: a
**taxa de mudança** é o que distingue ataque de estado.

## Interfaces

```go
type Detector interface {
    ID() string
    Detect(ctx context.Context, in Input) ([]Gap, error)
}

type Input struct {
    Assertions  AssertionIndex
    Collected   CollectedIndex
    Events      timeline.Reader
    Allowlist   Allowlist
    Clock       evidence.Clock
}

func Run(ctx context.Context, in Input, detectors []Detector) (Report, error)
```

Um detector por `gap_kind`, registrado em tabela ordenada. Adicionar tipo de gap = adicionar
uma entrada e um teste, sem tocar em nada existente. Esse é o critério de que o design está certo.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestReferencedMissingBasic` | doc cita `a.xlsx`, coleta não tem |
| `TestReferencedMissingSuppressedByAllowlist` | ruído não vira gap |
| `TestReferencedMissingNotAGapWhenVolumeNotCollected` | escopo |
| `TestJournalOrphan` | USN sintético |
| `TestSequenceGapEventRecordID` | 1,2,3,7,8 ⇒ gap 4–6 |
| `TestTemporalHoleThreshold` | cadência de 1/min com buraco de 6h |
| `TestHashMismatchAgainstManifest` | manifesto Catfish |
| `TestMassRenameWindow` | 200 renomeações em 90s ⇒ detecta; 200 em 30 dias ⇒ não |
| `TestEntropyShiftIgnoresAlreadyCompressed` | zip/jpg não disparam |
| `TestRansomwareScoreWeights` | tabela de combinações S1–S6 com scores esperados |
| `TestRansomwareNoFalsePositiveOnBackupVault` | diretório de arquivos criptografados estáticos |
| `TestGapIDIdempotent` | reexecução não duplica |
| `TestEveryGapHasProvenance` | invariante global sobre `corpus-gap` |
| `TestScoreMonotonicInWitnesses` | mais testemunhas nunca reduz confiança |

## DoD

- [ ] Precisão ≥ 0,95 e recall ≥ 0,90 em `corpus-gap` (gabarito de `docs/BENCHMARK-PROTOCOL.md` §6)
- [ ] Zero gaps sem `provenance`
- [ ] Cobertura de `internal/gapdetect` ≥ 85%
- [ ] CRAP máximo ≤ 32
- [ ] `reports/tasks/T06.json` inclui matriz de confusão por `gap_kind`

## Armadilha conceitual

A tentação é perguntar ao modelo "o que está faltando aqui?". Um encoder não pode responder isso
— ele não tem noção de ausência, só de similaridade. E um decoder responderia com fluência
inventada. A ausência é uma propriedade do **conjunto**, e conjuntos se comparam com código.
Se em algum momento o design fizer o modelo decidir presença/ausência, essa tarefa falhou,
mesmo com todos os testes verdes.
