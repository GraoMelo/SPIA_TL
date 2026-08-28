---
description: Executa uma tarefa do harness SEPIA-TL até o DoD.
agent: builder
---

Execute a tarefa $ARGUMENTS do harness SEPIA-TL.

1. Leia `docs/tasks/$ARGUMENTS-*.md` por inteiro, além de `AGENTS.md` e `docs/CONTRACTS.md`.
2. Verifique que as tarefas das quais ela depende têm `reports/tasks/*.json` com `status: done`.
   Se faltar alguma, pare e diga qual.
3. Liste os arquivos que serão criados ou alterados e confirme contra a seção "Entregáveis".
4. Implemente, incluindo todos os "Testes obrigatórios".
5. Rode `scripts/gate.sh $ARGUMENTS` (ou `scripts/gate.ps1 -Task $ARGUMENTS` no Windows).
6. Se cobertura ou CRAP reprovarem, refatore e repita — não reporte com gate vermelho.
7. Escreva `reports/tasks/$ARGUMENTS.json` com `deviations` preenchido.

Ao final, produza um resumo de no máximo 15 linhas: o que foi feito, números de cobertura e CRAP,
e o que ficou fora e por quê.
