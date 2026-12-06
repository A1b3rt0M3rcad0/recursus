# R-022 — Domínio de conciliação e vínculos externos

**Dependências:** R-006, R-012, R-020  
**Specs:** specs/05-*, specs/07-*, specs/09-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 9 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Domínio de conciliação e vínculos externos. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Estados, evidências, proposta, revisão humana, vínculos, versões, readback e auditoria; REST de comandos.

## Implementação
- [x] **I01 — Preparação:** base `ca38f001a80373224de1ebfbe275bcca3e8b36df`, dependências #8/#14/#22 fechadas, worktree exclusiva `/workspace/recursos-wt-R-022`, branch `feat/R-022-reconciliation-external-links`; contrato e escopo revisados. Issue #24 registrada como In Progress; Project v2 continua sem acesso/readback.
- [x] **I02 —** Modelados estados/versionamento para reconciliação, evidência, proposta, decisão, divergência e vínculo externo; contrato em `contracts/reconciliation.md` e migration 11.
- [x] **I03 —** Aprovação humana separada do proponente; evidência, proposta e decisão vinculadas ao hash externo; atualização do snapshot compartilhado usa comparação do hash esperado sob lock e invalida propostas/aprovações relacionadas; vínculos pendentes bloqueiam mutações e reversões irmãs; reversão exige hash novo; falha após aplicação é rejeitada; teto global e redução da alocação protegidos no banco.
- [x] **I04 —** Rotas REST de criação/atualização/leitura de conciliação e vínculo implementadas com scopes; consumidor registra aplicação/readback, sem cliente ou escrita direta ao CONGRES.

**Fronteira indicativa de escrita:** reconciliation, external_links, migrations/reconciliation. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [ ] **T01 —** A rodada completa `make ci` do HEAD final ainda precisa passar. O CI hospedado passou no HEAD anterior `2389ab982dcdeb90718d7b623149f76ffb25396d`; as correções adicionais estão no working tree desta rodada e aguardam um novo run. No código atual, testes/vet/build direcionados, migração v1→v11 e smoke Postgres específico passaram.
- [x] **T02 —** Testes de domínio, API e PostgreSQL passam. O smoke cobre proposta ≠ aprovação, snapshot compartilhado stale/CAS, invalidação de aprovações irmãs, bloqueio de mutação/reversão com vínculo pendente mesmo usando hash atual, hash de reversão novo, falha após aplicação, redução abaixo da reserva, idempotência/replay, teto concorrente, cross-tenant e readback. Fixtures são sintéticas; nenhuma origem externa foi chamada.

Proposta ≠ aprovação, stale, teto, idempotência, cross-tenant, falha parcial, revoke.

## Smoke e evidência
- [x] **S01 —** Smoke Postgres sintético passou com as regressões de snapshot compartilhado/CAS e reversão segura: `PASS: reconciliation proposal, shared-snapshot approval invalidation, pending-link protection, fresh reversal snapshots, sibling reversal race rejection, post-apply failure rejection, allocation ceiling reduction guard, idempotency, readback, reversal, tenant isolation and concurrent allocation ceiling`. `scripts/app-smoke.sh` com readiness também passou em execução anterior; CI hospedado repetirá os gates integrados no novo HEAD.

Criar proposta sintética, aprovar como humano, registrar vínculo e readback.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [ ] Decisão autenticada, reversível e historicamente rastreável.
- [ ] Testes específicos executados e evidenciados, sem regressões.
- [ ] Lint/build/CI aprovados; documentação e contratos atualizados.
- [ ] **Q01 —** Revisão de Standards/código por agente independente; achados resolvidos e rechecados.
- [ ] **Q02 —** Revisão de Spec/aceite e validação independente; confirmar escopo, testes e smoke no HEAD atual.
- [ ] **Q03 —** PR individual pronta, checks obrigatórios verdes, recibo de evidências com base/head SHA.

## Integração e encerramento (exclusivo do orquestrador)
- [ ] **M01 —** Autorização humana explícita para esta PR e HEAD SHA registrada; base conferida e nenhum check/review obsoleto.
- [ ] **M02 —** Merge commit confirmado na branch padrão; registrar PR, merge SHA e horário.
- [ ] **M03 —** Validação pós-merge na branch padrão (testes/smoke aplicáveis), resultado e evidência registrados.
- [ ] **M04 —** Sub-issue encerrada, checkbox correspondente na issue principal marcado e card Kanban em Done, com readback.

**Regra:** o implementador não marca M01–M04, não faz merge e não fecha issue. Se o gate não passar, manter card aberto; comunicar bloqueio. Use `Refs #<child>` na PR, sem `Closes/Fixes` automático.

## Fora de escopo
Tickets posteriores, alterações em sistemas externos não autorizadas e qualquer publicação de dados internos.
