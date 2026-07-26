# Threat model

## Ativos

- Imutabilidade e proveniencia do bundle original.
- Chaves TOFU e sua associacao a `key_id`.
- Eventos, receipts, objetos materializados e exports.
- Disponibilidade da workstation e confidencialidade de caminhos/conteudo forense.

## Adversario e entradas hostis

Considere hostis o TAR/Zstandard, todos os JSONs, nomes/tamanhos de entradas, payloads, sidecars, regras/modelos/adaptadores externos e workspaces trazidos de outra maquina. Um produtor comprometido pode assinar conteudo malicioso com chave valida.

## Controles implementados

- Bundle aberto sem escrita e sem extracao de caminhos.
- Bloqueio de traversal, absolutos, entradas especiais, duplicatas, multiplas raizes e limites de expansao/tamanho/contagem.
- Hash do arquivo, manifesto canonico e todos os payloads declarados coletados.
- Ed25519 e TOFU que recusa rebinding silencioso.
- Object store enderecado por conteudo; saidas atomicas, hashes, receipts e lock exclusivo.
- Adaptadores por subprocesso com protocolo JSONL, timeout/limites; Encoder e YARA fixam hashes de modelo/ruleset.
- Export HTML sem scripts/recursos externos e com CSP restritiva.

## Riscos residuais

- TOFU e vulneravel na primeira observacao e o store local pode ser apagado/adulterado por quem controla a conta.
- Assinatura autentica o manifesto, nao a intencao nem a seguranca do conteudo.
- Defaults permitem entradas muito grandes; exaustao de CPU, RAM ou disco continua possivel.
- Parsers processam bytes hostis no mesmo processo do core; nao ha sandbox.
- Colisoes case-insensitive sao apenas reportadas. Analistas Windows devem trata-las antes de qualquer export/materializacao manual.
- Metadados e exports podem conter PII, segredos, comandos e caminhos. Permissoes `0600/0700` sao solicitadas, mas semantica ACL varia no Windows.
- Caminhos absolutos do bundle podem aparecer em `operation.json`; compartilhar workspace pode revelar a topologia local.
- O gateway YARA entrega caminhos de objetos ao subprocesso; o Encoder recebe apenas campos canonicos selecionados, mas esses ainda podem conter dados sensiveis.
- Nao ha assinatura dos outputs Sepia, atestacao de build, sandbox de adapter ou limpeza segura de disco.

## Operacao segura

Use host isolado, filesystem com espaco limitado/monitorado, trust store protegido e fingerprints confirmadas fora de banda. Fixe hashes de corpus, regras, modelos e executaveis; rode como usuario sem privilegio; nao abra payloads com ferramentas nao isoladas; preserve logs e trate workspace/export como evidencia derivada sensivel.
