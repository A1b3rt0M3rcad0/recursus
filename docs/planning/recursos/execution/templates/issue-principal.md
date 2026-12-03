# RECURSOS — Implementação da plataforma (MVP + expansão)

<!-- recursos-epic:RECURSOS-EPIC-v2 -->

**Objetivo:** entregar plataforma de ingestão e normalização de recursos públicos, granularidade federal/estadual/municipal, dados com proveniência, REST, MCP, dashboard e piloto de conciliação externa com CONGRES.

**Baseline:** {BASELINE} · **Kanban:** {KANBAN} · **Branch padrão:** {BRANCH}

## Regras de conclusão
Cada sub-issue equivale a uma SPEC e uma PR. Marcar somente após merge na branch padrão, pós-merge aprovado e sub-issue fechada. Não contar PR aberta, pronta ou mergeada sem validação. MVP = R-001–030; R-031 expansão sob autorização específica.

## Checklist mestre (31 sub-issues)

### Onda topológica 1
- [ ] {{R-001}} — Bootstrap do repositório e CI <!-- ticket:R-001 -->

### Onda topológica 2
- [ ] {{R-002}} — Discovery de fontes federais e IBGE <!-- ticket:R-002 -->
- [ ] {{R-003}} — Discovery de fontes estaduais e TCE <!-- ticket:R-003 -->
- [ ] {{R-004}} — Discovery municipal e planilha de Convênios <!-- ticket:R-004 -->
- [ ] {{R-005}} — Geografia, identidade e tenancy <!-- ticket:R-005 -->

### Onda topológica 3
- [ ] {{R-006}} — Autenticação, RBAC e trilha de auditoria <!-- ticket:R-006 -->
- [ ] {{R-007}} — Registro de fontes, raw storage e manifests <!-- ticket:R-007 -->

### Onda topológica 4
- [ ] {{R-008}} — Scheduler, fila, checkpoints e sincronização <!-- ticket:R-008 -->
- [ ] {{R-009}} — Core canônico de emendas e instrumentos <!-- ticket:R-009 -->

### Onda topológica 5
- [ ] {{R-010}} — Core de eventos financeiros e atribuição <!-- ticket:R-010 -->
- [ ] {{R-011}} — Parser, normalização e quarentena <!-- ticket:R-011 -->

### Onda topológica 6
- [ ] {{R-012}} — Identidade, deduplicação e precedência <!-- ticket:R-012 -->

### Onda topológica 7
- [ ] {{R-013}} — Adapter CGU Portal da Transparência <!-- ticket:R-013 -->
- [ ] {{R-014}} — Adapter Transferegov Especiais <!-- ticket:R-014 -->
- [ ] {{R-015}} — Adapters Transferegov Parcerias e Discricionárias <!-- ticket:R-015 -->
- [ ] {{R-016}} — Adapter SC Transferências e SEF <!-- ticket:R-016 -->
- [ ] {{R-017}} — Adapter TCE/SC e emendas ALESC/DOE <!-- ticket:R-017 -->
- [ ] {{R-018}} — Adapter transparência municipal e LOA <!-- ticket:R-018 -->
- [ ] {{R-019}} — Adapter Sheets Convênios somente leitura <!-- ticket:R-019 -->

### Onda topológica 8
- [ ] {{R-020}} — Busca, filtros e métricas consolidadas <!-- ticket:R-020 -->

### Onda topológica 9
- [ ] {{R-021}} — REST API de consulta e fontes <!-- ticket:R-021 -->
- [ ] {{R-022}} — Domínio de conciliação e vínculos externos <!-- ticket:R-022 -->

### Onda topológica 10
- [ ] {{R-023}} — MCP Streamable HTTP de leitura <!-- ticket:R-023 -->
- [ ] {{R-025}} — Dashboard base e visão geral <!-- ticket:R-025 -->
- [ ] {{R-029}} — Monitoramento, webhooks e operação <!-- ticket:R-029 -->

### Onda topológica 11
- [ ] {{R-024}} — MCP de conciliação e sincronização <!-- ticket:R-024 -->
- [ ] {{R-026}} — Dashboard de emendas, instrumentos e execução <!-- ticket:R-026 -->
- [ ] {{R-027}} — Dashboard de conciliação, fontes e auditoria <!-- ticket:R-027 -->

### Onda topológica 12
- [ ] {{R-028}} — Piloto com agente externo e CONGRES <!-- ticket:R-028 -->

### Onda topológica 13
- [ ] {{R-030}} — Hardening, deploy, backup e aceite MVP <!-- ticket:R-030 -->

### Onda topológica 14
- [ ] {{R-031}} — Expansão fontes complementares e novos municípios <!-- ticket:R-031 -->

## Gates e aceite do programa
- [ ] G0 — fundação e ambiente reproduzível.
- [ ] G1 — discovery documentado e fontes verificadas ou limitadas.
- [ ] G2 — raw→canonical, proveniência, cobertura e ausência de dupla contagem.
- [ ] G3 — REST/MCP/dashboard e segurança.
- [ ] G4 — conciliação piloto autorizada e readback, sem inventar dados.
- [ ] G5 — staging, restore, observabilidade, UAT e homologação.
- [ ] MVP R-001–030 concluído e aprovado; release explicitamente autorizada.
- [ ] R-031 expansão concluída (ou retirada do escopo somente por autorização registrada).

## Controle do lote ativo
Quantidade autorizada: — | Lote: — | Base: — | Estado: nenhum lote em execução.
Último relatório: — | Próximos elegíveis: recalcular pelo DAG.

## Encerramento
A issue principal só fecha quando todos os filhos no escopo estiverem concluídos e os gates aprovados. Lacunas de cobertura e blockers ficam explícitos; não fechar para aparentar conclusão.
