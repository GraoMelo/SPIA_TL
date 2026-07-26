# Integridade, confianca e cobertura

Os tres eixos sao independentes. Nunca converta um deles em um unico selo de "bundle seguro".

## Integridade

Responde se bytes e declaracoes conferem. O dominio usa `unknown`, `verified`, `partial_verified` e `corrupted`; o resultado detalhado do intake usa `unknown`, `verified`, `partial`, `missing`, `invalid`, `untrusted` e `unsupported` por componente.

- `package`: arquivo/estrutura e SHA-256 externo, quando fornecido.
- `manifest`: schema e hash do JSON canonico.
- `signature`: autenticidade criptografica do manifesto.
- `payload`: existencia, tamanho e SHA-256 de cada item coletado.
- `collection`: completude declarada da coleta, nao integridade dos bytes.
- `custody`: presenca/completude minima de metadados, nao prova juridica.

## Confianca

Responde se a chave signataria observada e a chave esperada localmente. Estados: `unknown`, `tofu_new`, `tofu_trusted`, `tofu_conflict`.

Uma assinatura `verified` pode coexistir com confianca `unknown` quando nenhum store e fornecido, ou `tofu_new` na primeira observacao. TOFU impede troca silenciosa posterior, mas nao prova que a primeira chave pertencia ao produtor correto.

O store calcula o nome do registro como SHA-256 do `key_id`, guarda chave base64, fingerprint e primeiro horario. A publicacao e append-only e nao substitui registros. Distribua/verifique fingerprints por canal independente antes de promover um caso sensivel.

## Cobertura

Responde quanto da coleta foi obtido e quanto o Sepia conseguiu interpretar.

- `collection.partial` deriva de `error_count`, `partial_count` ou status de coleta inesperado.
- Artefato verificado sem parser continua integro, mas sem cobertura analitica.
- Erro de parser vira warning e pode reduzir cobertura sem invalidar o bundle.
- Journald binario usa parser Go defensivo. Se apenas parte das entradas for decodificada, a cobertura fica `partial_entries` com contadores, sem ocultar a perda.
- Encoder/YARA desabilitados reduzem enriquecimento, nao a timeline deterministica.

O modelo atual nao persiste um percentual agregado de cobertura. Relatorios devem apresentar componentes, warnings, contagens e parsers ausentes separadamente, sem inventar uma metrica unica.
