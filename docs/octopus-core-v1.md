# Contrato real do bundle Octopus Core v1

## Envelope

O intake aceita somente um arquivo regular, nao vazio, com sufixo `.tar.zst`. O stream deve ser um TAR Zstandard com exatamente uma raiz. Sao rejeitados caminhos absolutos, `..`, NUL, caminhos excessivos, duplicatas, entradas especiais e limites excedidos. Colisoes apenas por caixa sao reportadas, nao rejeitadas.

O arquivo nunca e extraido como arvore. O intake faz uma primeira passagem para hash/estrutura/metadados e uma segunda para SHA-256 dos payloads; a materializacao posterior usa objetos separados.

## Arquivos reconhecidos

Os nomes sao reconhecidos pelo basename, em qualquer ponto sob a raiz, sem diferenca de caixa. Duplicar um mesmo basename de metadado e erro.

Obrigatorios:

- `octopus_manifest.json`
- `octopus_manifest.sha256`

Assinatura exigida por `app.Validate`/`app.Analyze`:

- `octopus_manifest.sig`
- um entre `octopus_meta.json`, `octopus_manifest.sig.meta.json` ou `octopus_manifest.signature.json`, nessa precedencia

Metadados opcionais coletados incluem `artifact_index.json[l]`, `collection.json`, `collection_manifest.json`, `custody.json`, `chain_of_custody.json`, `ingest_validation.json`, warnings/errors e `receipt.json`.

## Manifesto

O JSON deve ter `schema_version: "octopus-manifest-v1"`; `schema` e aceito como fallback somente quando `schema_version` esta vazio. Campos desconhecidos sao tolerados para evolucao aditiva.

`bundle_id` e usado; se vazio, recebe `octopus_bundle_id`. Registros de artefato sao concatenados, sem deduplicacao, nesta ordem:

1. `artifact_results`
2. `artifacts`
3. `payloads`
4. `files`
5. `collection.artifacts`
6. `collection.payloads`

Para cada registro coletado, o caminho e o primeiro nao vazio entre `target_path`, `dst_path`, `bundle_path`, `archive_path`, `relative_path`, `stored_path` e `path`. O tamanho prefere `bytes_written` quando nao zero, senao `size`. `collected` explicito prevalece; sem ele, status vazio, `collected` ou `COLLECTED` significa coletado.

Todo payload coletado precisa existir no TAR, ter tamanho exato e SHA-256 hexadecimal de 64 caracteres que corresponda ao conteudo. Registros nao coletados entram no inventario com verificacao `manifest_verified`, mas seus bytes nao sao verificados.

## Canonicalizacao e assinatura

O hash em `octopus_manifest.sha256` e calculado sobre JSON canonico, nao sobre os bytes originais. A canonicalizacao ordena chaves de objetos lexicograficamente, preserva ordem de arrays, rejeita JSON extra e serializa numeros conforme `encoding/json`.

O sidecar aceita hash isolado, `SHA256:<hex>` ou formato GNU apontando para `octopus_manifest.json`.

A assinatura e Ed25519 sobre os bytes canonicos. A chave publica aceita PEM PKIX, bytes crus, base64 ou hexadecimal. A assinatura aceita bytes crus, base64, hexadecimal ou envelope JSON `{ "alg", "kid", "sig" }`. O algoritmo deve ser `Ed25519`; `alg`/`kid` do envelope, se presentes, devem concordar com os metadados.

## Hash externo

O SHA-256 do arquivo `.tar.zst` completo pode vir do argumento esperado ou de sidecar. Se nenhum sidecar for indicado, `<bundle>.sha256` e descoberto automaticamente. Se argumento e sidecar divergirem, a validacao falha antes da comparacao com o bundle.

## Limites padrao

| Limite | Padrao |
|---|---:|
| Entradas TAR | 5.000.000 |
| Payload individual | 1 TiB |
| Caminho | 4096 bytes |
| Razao de expansao | 100x |
| Manifesto/metadado principal | 256 MiB |
| Indice de artefatos | 256 MiB |
| Registros do manifesto | 5.000.000 |

Esses limites reduzem risco, mas os defaults ainda permitem alto consumo de CPU, disco e memoria. Ajuste-os no chamador para o ambiente operacional.
