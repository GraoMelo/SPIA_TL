# T01 — Congelar a compatibilidade de bundle Catfish/Needlefish

| Campo | Valor |
|---|---|
| Fase | 1 |
| Paralelizável | sim (com T02, T11) |
| Agente | builder + reviewer |
| Depende de | T00 |
| Bloqueia | T04, T14 |

## Objetivo

Transformar "o nome do algoritmo documenta a regra implementada" em **prova executável**. Hoje a
documentação do Catfish diz que a compatibilidade bit a bit com uma versão externa do Needlefish
precisa ser confirmada com vetores de 0, 1, 2, 3 e 5 arquivos antes de declarar interoperabilidade
formal. Esta tarefa produz esses vetores e o teste que os fixa para sempre.

## Escopo

**Dentro:** vetores golden, implementação de referência isolada, testes de round-trip,
verificação de assinatura, definição do caso de 0 arquivos.
**Fora:** mudar o algoritmo. Se algo estiver errado no algoritmo, **pare e escreva ADR**;
não conserte em silêncio — bundles já emitidos dependem do comportamento atual.

## Especificação detalhada

### 1. Implementação de referência

`internal/bundle/merkle.go` (ou onde já viva) expõe:

```go
const AlgorithmFileV2 = "catfish-merkle-file-v2"

type LeafInput struct {
    Path   string `json:"path"`
    Size   int64  `json:"size"`
    SHA256 string `json:"sha256"`
}

func CanonicalJSON(v any) ([]byte, error)         // chaves ordenadas, sem espaços
func LeafHash(in LeafInput) [32]byte              // SHA256(0x00 || canonical)
func NodeHash(left, right [32]byte) [32]byte      // SHA256(0x01 || left || right)
func Root(leaves []LeafInput) ([32]byte, error)   // ordena por Path antes
func Proof(leaves []LeafInput, i int) (MerkleProof, error)
func VerifyProof(root [32]byte, p MerkleProof) bool
```

Regras que o teste tem que travar:

1. Ordenação por `Path` em bytes UTF-8 crus — **não** `strings.ToLower`, **não** locale.
   Teste com `A.txt`, `a.txt`, `Z.txt`, `á.txt`, `_.txt` e prove a ordem esperada.
2. Nível com número ímpar de nós duplica o último nó (não promove; duplica).
3. `canonical` produz inteiro sem notação científica e sem `.0`.
4. **Caso de 0 arquivos:** hoje indefinido. Congele agora. Recomendação: `Root([]) = SHA256("")`
   e registre a escolha em `docs/CONTRACTS.md` §4. Qualquer opção serve, **desde que fique escrita**.

### 2. Vetores golden

`internal/bundle/testdata/merkle-vectors.json`, com exatamente os casos exigidos pela
documentação — 0, 1, 2, 3 e 5 arquivos — e mais três de armadilha:

| Vetor | Conteúdo | Por que existe |
|---|---|---|
| `v0` | 0 arquivos | caso de borda congelado |
| `v1` | 1 arquivo | folha == root? provar |
| `v2` | 2 arquivos | par exato |
| `v3` | 3 arquivos | primeiro nível ímpar |
| `v5` | 5 arquivos | dois níveis ímpares em sequência |
| `vU` | paths com acento, CJK e emoji | ordenação por bytes |
| `vE` | arquivo de tamanho 0 | `size: 0` no canonical |
| `vD` | dois paths que só diferem no case | ordenação estável |

Cada vetor grava `leaves[]`, `expected_root`, e, para `v3` e `v5`, `proofs[]` completos com
índice, folha e irmãos **com orientação**.

### 3. Assinatura

`SignManifest(priv ed25519.PrivateKey, manifestBytes []byte) Signature` assina os **bytes exatos**
do arquivo. Teste que prova a armadilha: reserializar o manifesto (mesmo conteúdo semântico,
espaçamento diferente) **invalida** a assinatura. Se esse teste passar sem falhar a verificação,
a implementação está reserializando em algum ponto e é bug.

`KeyID = hex(SHA256(rawEd25519PublicKey))`, 32 bytes crus, não PEM, não DER.

### 4. Round-trip com o Needlefish

`scripts/interop-needlefish.sh` monta um bundle com cada vetor, executa o verificador do
Needlefish e compara roots. Enquanto não houver binário do Needlefish disponível no ambiente,
o script sai com código 77 (skip) e o teste Go registra `interop: unverified` no report —
**nunca** `interop: ok`. Declarar interoperabilidade não verificada é a única falha desta tarefa
que não tem conserto depois.

## Testes obrigatórios

| Teste | Verifica |
|---|---|
| `TestMerkleVectors` | table-driven sobre os 8 vetores |
| `TestRootStableUnderInputOrder` | embaralhar entrada 100× ⇒ mesmo root |
| `TestOddLevelDuplicatesLast` | inspeção de nível intermediário em `v3` e `v5` |
| `TestProofRoundTrip` | toda folha de `v5` verifica contra o root |
| `TestProofRejectsWrongSibling` | flip de 1 bit no irmão ⇒ falha |
| `TestCanonicalJSONKeyOrder` | struct com campos fora de ordem |
| `TestCanonicalJSONNoScientificNotation` | `size = 1e9` |
| `TestSignatureOverExactBytes` | reserialização invalida |
| `TestKeyIDIsRawKeyHash` | contra vetor conhecido |
| `TestEmptyTreeRootFrozen` | valor literal, com comentário citando o ADR |

## DoD

- [ ] 8 vetores versionados e passando
- [ ] `docs/CONTRACTS.md` §4 atualizado com o root de árvore vazia
- [ ] Cobertura do pacote ≥ 95% (é código de contrato; não negocie)
- [ ] CRAP máximo do pacote ≤ 15
- [ ] `reports/tasks/T01.json` com campo `"interop": "ok" | "unverified"` honesto
