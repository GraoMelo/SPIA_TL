# Workspace e recuperacao

Use um diretorio novo, fora da arvore de evidencias e fora do repositorio. O bundle de origem permanece somente leitura.

```text
workspace/
  operation.json
  operation.lock
  data/<stage>/part-000000-<sha256>.jsonl
  receipts/<receipt-id>.json
  state/transitions.jsonl
  state/stages/<stage>-<input-hash>.json
  bundles/<bundle-id>/validation.json
  objects/<conteudo enderecado por hash>
  exports/
  hosts/ global/ models/ adapters/ logs/ quarantine/ temp/
```

`operation.json` segue `sepia-operation-v1`. Fragmentos sao imutaveis: uma segunda saida no mesmo indice com hash diferente e recusada. O receipt referencia caminho relativo, hash e contagem. O lock e exclusivo; locks antigos sao reportados como stale e nunca removidos automaticamente.

## Procedimento de recuperacao

1. Preserve bundle, workspace e logs; trabalhe em copia do workspace se houver suspeita de comprometimento.
2. Confirme que nenhum processo Sepia usa o workspace. Remova `operation.lock` apenas apos verificar PID, horario e ownership manualmente.
3. Execute primeiro `recover --dry-run` quando existir um frontend CLI, ou chame `app.Recover(root, true)` via integracao.
4. Revise `invalid_receipt`, `unsafe_output_path`, `missing_output` e `hash_mismatch`. Divergencia de hash pede quarentena/investigacao, nao reparo in-place.
5. Saidas orfas e temporarios JSONL completos sao preservados. Apenas `.tmp` vazio, truncado ou com JSON invalido pode ser removido por recuperacao nao dry-run.
6. Execute `resume --workspace DIR --execute`. O pipeline valida markers e receipts e reutiliza apenas estagios completos cujo input hash confere; nao edite receipts nem fragmentos confirmados.

`recover` audita receipts e `data/`; `resume` reexecuta a validacao do bundle e reentra no pipeline. Markers divergentes, outputs ausentes ou hashes inesperados interrompem a retomada em vez de reparar evidencia ou resultados in-place.
