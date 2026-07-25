# Schemas JSON

Schemas Draft 2020-12 para os JSON efetivamente persistidos pelo core:

- `operation.schema.json`: `workspace.Metadata` (`operation.json`)
- `operation-manifest.schema.json`: manifesto de entrada multi-bundle `sepia-operation-manifest-v1`
- `event.schema.json`: `domain.EventRecord` (uma linha de events JSONL)
- `receipt.schema.json`: `domain.ReceiptRecord`
- `episode.schema.json`: `domain.EpisodeRecord`
- `insight.schema.json`: `domain.InsightRecord`
- `validation.schema.json`: `bundle.Result` (`validation.json`)

Os schemas usam `additionalProperties: false` para detectar drift no consumidor, embora o decoder Go em geral ignore campos desconhecidos. Campos com `omitempty` nao sao obrigatorios; `timestamp_utc` do evento e obrigatorio mas pode ser `null`, reproduzindo o ponteiro sem `omitempty`.

Validadores devem resolver `$id` como URI, aplicar Draft 2020-12 e validar cada linha JSONL separadamente. Estes schemas nao substituem validacao criptografica, semantica ou de cobertura.
