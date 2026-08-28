# ADR-002 — Seleção do arm de índice

**Status:** pending measurements
**Data:** 2026-08-28
**Contexto:** escolher um `index.Store` de produção entre os arms A (LanceDB sidecar),
B (Qdrant) e C (nativo SQLite FTS5 + varredura vetorial), com critério fixado *antes*
de ver números. Critério em `docs/BENCHMARK-PROTOCOL.md` §7.

## 1. Critérios pré-registrados (ordem)

1. precisão de gap ≥ 0,95 (eliminatório)
2. `recall@10` dentro de 3 pp do melhor arm (eliminatório)
3. p95 de consulta híbrida
4. throughput de ingestão
5. custo operacional (o arm C não tem servidor para manter)

Empate técnico dentro de 10% resolve pelo item 5. Arms não escolhidos permanecem atrás
da interface por no mínimo um ciclo de release.

## 2. Decisão

**Nenhuma.** As medições comparáveis (3 arms × 2 SOs × 3 execuções contra `corpus-a` e
`corpus-gap` completos) ainda não existem. O runner `sepia-bench` e os geradores
determinísticos estão prontos; os números de produção não.

Não se escolhe vencedor com stand-in sintético, corpus minúsculo ou métricas de
`hashWalk`. Publicar um arm “vencedor” agora seria exatamente o viés que o protocolo
foi escrito para impedir.

## 3. Limitação do runner neste marco

- `gen-corpus --kind a` **não** gera 50.000 arquivos / ~40 GB. Escreve um stand-in
  minúsculo, salvo `SEPIA_BENCH_FULL=1`. `SEPIA_BENCH_TINY=1` força contagens minúsculas
  também em `mini` e `gap`. `kind mini` nunca é o corpus-a.
- Windows não consegue descartar o page cache; isso deve constar em todo report nativo.
- O `run` atual mede varredura+hash do corpus, não ingestão real nos sidecars A/B nem
  no store C. Query golden usa ranking sintético para exercitar recall@K/MRR, não
  qualidade do índice.

## 4. o que teria mudado a decisão

Como ainda não há escolha, os gatilhos abaixo são o teste de que o critério é
operacional — cada um inverteria uma escolha futura, se os números fossem outros:

1. **Gap precision.** Se o arm líder em latência/throughput tiver precisão de gap
   < 0,95, está eliminado, mesmo que seja o mais rápido. Um gap inventado destrói laudo.
2. **recall@10.** Se o arm preferido ficar a mais de 3 pontos percentuais do melhor
   recall@10, está eliminado, mesmo com p95 melhor.
3. **p95 híbrida.** Se o arm C (controle, sem servidor) tiver p95 de consulta híbrida
   dentro de 10% do arm mais rápido que passou nos eliminatórios, o item 5 desempata
   a favor de C.
4. **Ingestão.** Se o arm escolhido pelos itens 1–3 entregar menos da metade do
   throughput do melhor arm restante, a escolha é reaberta: o critério 4 deixa de ser
   desempate e volta à mesa.
5. **Custo operacional.** Se A ou B só forem operáveis no Windows nativo via
   `/mnt/c` ou sidecar instável (encoderfile sem binário MSVC), isso conta no item 5
   mesmo que os números brutos de Linux/WSL favoreçam A/B. Gargalo de I/O do Docker
   Desktop ou corpus em `/mnt/c` não é resultado do índice — é achado, não vencedor.

Se um desses gatilhos não puder ser avaliado com o report publicado, o critério não
estava operacional e a ADR permanece em `pending measurements`.
