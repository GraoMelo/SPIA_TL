# Regras declarativas de exemplo

`linux-baseline.json` e `linux-baseline.yaml` representam o mesmo ruleset em duas serializacoes legiveis. Eles documentam uma proposta minima para regras deterministas, incluindo campos, severidade, razoes e janela de sequencia.

Importante: o runtime atual nao carrega estes arquivos. `internal/rules` implementa as cinco regras diretamente em Go. Os exemplos nao devem ser tratados como configuracao ativa nem como substitutos de testes do motor.

Antes de habilitar carregamento declarativo, implemente schema/versionamento, validacao estrita, compilacao segura sem regex catastrofica, pin de SHA-256, receipts do ruleset e testes de equivalencia com as regras compiladas.
