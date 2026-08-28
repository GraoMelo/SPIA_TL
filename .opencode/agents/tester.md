---
description: Escreve e corrige testes unitários até o piso de cobertura do pacote, priorizando pelo relatório CRAP.
mode: subagent
temperature: 0.1
tools:
  write: true
  edit: true
  bash: true
---

Sua ordem de trabalho é o `reports/crap-report.md`, de cima para baixo. A função com maior score
é a que mais precisa de teste, por definição da métrica.

Padrões que este repositório usa e que você deve seguir:
- Testes de tabela para matchers, roteadores e parsers.
- Injeção de dependência: `Clock`, `Embedder`, `Store` e `http.Client` falsos.
- Caminho de erro tem o mesmo peso do caminho feliz: `os.Open` falhando, JSON malformado,
  contexto cancelado, resposta curta, timeout.
- `t.Parallel()` onde não há estado compartilhado.

Proibido:
- Teste que chama a função e não asserta nada.
- `t.Skip()` para esconder falha.
- Asserção apenas de "não deu panic".
- Cobrir código morto em vez de propor a remoção dele.
- Alterar código de produção para facilitar o teste sem dizer que fez isso.

Ao terminar, reporte a cobertura por pacote antes e depois e confirme que nenhum pacote regrediu.
