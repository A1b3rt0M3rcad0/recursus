# RECURSOS — Plano de implementação v2.0 — execução agentic por issues
**Data de referência:** 03/12/2026 | **Repositório:** https://github.com/A1b3rt0M3rcad0/recursos.git

Use `make scheduler-smoke` para validar localmente filas, admissão, enqueue auditado, leases, checkpoints, retry, fail-fast 401/403 e snapshots com dados sintéticos.

## Missão
Criar uma plataforma de dados sobre emendas, convênios, transferências e sua execução, com granularidade territorial, temporal, institucional e financeira. Servir dashboard, API REST e MCP a partir do mesmo núcleo. Um agente externo, equipado com RECURSOS MCP e CONGRES MCP, realiza a interpretação e a reconciliação sem tornar os produtos dependentes entre si.

## Como utilizar este pacote
1. Leia `specs/01-produto.md` e `specs/02-arquitetura.md`.
2. Use `specs/03-fontes.md` e `contracts/fontes.json` como registro de discovery e critérios de habilitação; não confunda documentação publicada com coleta validada.
3. Antes de implementar, siga `execution/00-publicacao-github.md`: publicar specs versionadas, criar uma issue principal e 31 sub-issues nativas, cadastrar dependências e Kanban, validar readback.
4. Execute `execution/prompts/02-executar-lote.md` com N tickets autorizados, respeitando elegibilidade e gates. Cada sub-issue é uma mini-SPEC e uma PR independente; worktree exclusiva, revisão e testes independentes, aprovação humana e validação pós-merge.
5. Consulte os contratos propostos de API/MCP, esquema e fixtures. São insumos de implementação, não código de produção nem integração já testada.
6. Faça piloto com Imbituba/SC (IBGE 4207304) e exercícios 2024–2026; expanda a cobertura histórica por fonte somente após medir completude. Planeje desde o início para outros municípios, sem prometer cobertura nacional municipal automática.

## Entrada operacional (v2)
- `execution/00-publicacao-github.md`: cadastro e verificação do backlog, relações nativas e Kanban.
- `execution/01-protocolo.md`: execução sequencial/em lotes, bloqueios e papéis.
- `execution/02-kanban.md`: estado, campos, transições e sincronização.
- `execution/03-pr-e-evidencias.md`: gates, evidências, autorização e merge.
- `execution/04-ondas-e-paralelismo.md`: ondas do DAG, exemplos de lotes e conflitos.
- `execution/kanban-inicial.csv`: 31 linhas de referência para setup, sem IDs GitHub fictícios.
- `execution/prompts/`: prompts para setup, lote, subagentes, merge e recuperação.
- `execution/templates/`: issue principal, PR, comentário de status e handoff.
- `execution/backlog.json`: DAG com ondas e fronteiras de escrita; `execution/scripts/render_backlog.py`: validação/render offline sem chamadas ao GitHub.

A versão 2 preserva as specs/contratos originais; nenhum cadastro no GitHub foi realizado nesta atualização.

## Conteúdo
- Specs: produto, arquitetura, fontes, ingestão, domínio, qualidade, API/MCP, dashboard, reconciliação, operação e testes.
- Contracts: catálogo de fontes, JSON Schema canônico, contrato MCP, OpenAPI inicial, esquema SQL de referência.
- Issues: sequência de implementação com escopo, dependências, testes, aceite e smoke.
- Fixtures: dados sintéticos, sem informações internas; casos de múltiplas fontes e alocações.
- ROADMAP: ondas, gates e definição de pronto.

## Decisões propostas (revisáveis)
Go + PostgreSQL + React/TypeScript; monólito modular, worker separado, MCP Streamable HTTP, REST, armazenamento de artefatos brutos em storage privado; fila em PostgreSQL. Dados operacionais não devem ser enviados ao GitHub (repositório público). Integrações governamentais somente leitura. Escritas em CONGRES pelo agente externo após validação/aprovação. Planilha de Convênios em leitura, sem publicação de conteúdo administrativo.

## Estado real
Este pacote é um plano, não uma implementação. As fontes foram pesquisadas em páginas oficiais; não houve chamadas de extração completas nem medição de cobertura. URLs de APIs comprovadas apontam para documentação; parâmetros, limites e campos efetivos devem ser congelados em discovery. O painel TCE/SC é dinâmico e a consulta direta aos dados abertos estaduais não foi acessível na pesquisa. Nenhum dado foi importado nem nenhum registro alterado no CONGRES/GitHub nesta atualização do ZIP. O harness e a licença publicados anteriormente devem ser preservados, e sua instalação ainda exige validação efetiva.
