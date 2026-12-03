# Roadmap e execução

Ordem lógica: foundation + descoberta → ingestão/core → adapters → projeções e interfaces → conciliação → dashboard → piloto → operação/expansão. Issues têm dependências explícitas; podem rodar em paralelo apenas se independentes, com branches/worktrees e contrato base já mergeado. A estimativa de duração fica a cargo da equipe após os spikes de fontes, pois disponibilidade de dados é variável.

## Gates
- G0: bootstrap, CI e ambiente reproduzível; sem dados reais no Git.
- G1: catálogo e discovery por fonte, evidência de URL e schema; fonte não verificada permanece manual/blocked.
- G2: raw→canonical reprocessável e idempotente, cobertura e proveniência; dados piloto de três esferas (municipal oficial ou fallback documentado) e planilha interna, sem dupla contagem.
- G3: REST/MCP seguros, contratos, queries consistentes e dashboard funcional.
- G4: conciliação em dry-run de toda a população elegível, revisão por amostra e pelo menos um caso documentado de atualização autorizada com readback; registrar falhas e pendências.
- G5: operação de staging/produção, restore, observabilidade, UAT e relatório de cobertura. Não bloquear piloto por fontes complementares; indicar lacunas.

## Processo por issue — normativo v2
A issue-mãe contém o checklist dos 31 tickets, as waves e gates. Cada sub-issue nativa é uma SPEC autocontida com uma PR individual. O protocolo detalhado está em `execution/01-protocolo.md`; o cadastro está em `execution/00-publicacao-github.md`. Antes do primeiro lote, verificar a publicação de todos os vínculos e dependências e os cards do Kanban. O orquestrador seleciona até N tickets Ready, nunca apenas os N primeiros da lista. Dependências precisam estar mergeadas **e** validadas pós-merge. Tickets independentes ainda exigem fronteiras de escrita disjuntas. Implementação, revisão, testes, smoke e CI antecedem a autorização humana; merge commit serial; somente pós-merge validado permite Done. O milestone MVP requer R-001–030 e os gates; R-031 é expansão, permanece aberto até autorização de execução e conclusão. A issue-mãe só encerra após todos os 31 ou revisão explícita do escopo.

## Release
MVP = Imbituba, 2024–2026 + instrumentos vigentes anteriores, com leitura federal/estadual/municipal/planilha e agentes externos; expansão por município e UF só após habilitar fontes. O estado real de cobertura, não quantidade arbitrária de registros, determina o aceite.

## Backlog ordenado

| Issue | Escopo | Dependências |
|---|---|---|
| R-001 | Bootstrap do repositório e CI | — |
| R-002 | Discovery de fontes federais e IBGE | R-001 |
| R-003 | Discovery de fontes estaduais e TCE | R-001 |
| R-004 | Discovery municipal e planilha de Convênios | R-001 |
| R-005 | Geografia, identidade e tenancy | R-001 |
| R-006 | Autenticação, RBAC e trilha de auditoria | R-005 |
| R-007 | Registro de fontes, raw storage e manifests | R-005 |
| R-008 | Scheduler, fila, checkpoints e sincronização | R-007 |
| R-009 | Core canônico de emendas e instrumentos | R-005, R-007 |
| R-010 | Core de eventos financeiros e atribuição | R-009 |
| R-011 | Parser, normalização e quarentena | R-007, R-009 |
| R-012 | Identidade, deduplicação e precedência | R-010, R-011 |
| R-013 | Adapter CGU Portal da Transparência | R-002, R-008, R-012 |
| R-014 | Adapter Transferegov Especiais | R-002, R-008, R-012 |
| R-015 | Adapters Transferegov Parcerias e Discricionárias | R-002, R-008, R-012 |
| R-016 | Adapter SC Transferências e SEF | R-003, R-008, R-012 |
| R-017 | Adapter TCE/SC e emendas ALESC/DOE | R-003, R-008, R-012 |
| R-018 | Adapter transparência municipal e LOA | R-004, R-008, R-012 |
| R-019 | Adapter Sheets Convênios somente leitura | R-004, R-008, R-012 |
| R-020 | Busca, filtros e métricas consolidadas | R-012, R-013, R-014, R-015, R-016, R-017, R-018, R-019 |
| R-021 | REST API de consulta e fontes | R-006, R-020 |
| R-022 | Domínio de conciliação e vínculos externos | R-006, R-012, R-020 |
| R-023 | MCP Streamable HTTP de leitura | R-021 |
| R-024 | MCP de conciliação e sincronização | R-022, R-023 |
| R-025 | Dashboard base e visão geral | R-021 |
| R-026 | Dashboard de emendas, instrumentos e execução | R-025 |
| R-027 | Dashboard de conciliação, fontes e auditoria | R-022, R-025 |
| R-028 | Piloto com agente externo e CONGRES | R-024, R-026, R-027 |
| R-029 | Monitoramento, webhooks e operação | R-020, R-022 |
| R-030 | Hardening, deploy, backup e aceite MVP | R-028, R-029 |
| R-031 | Expansão fontes complementares e novos municípios | R-030 |
