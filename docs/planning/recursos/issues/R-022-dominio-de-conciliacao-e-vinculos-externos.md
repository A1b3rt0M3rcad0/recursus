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
- [x] **I01 — Preparação:** base `ca38f001a80373224de1ebfbe275bcca3e8b36df`, dependências #8/#14/#22 fechadas, worktree exclusiva `/workspace/recursos-wt-R-022`, branch `feat/R-022-reconciliation-external-links`; contrato e escopo revisados. Issue #24 fechada após PR #55; Project v2 continua sem acesso/readback.
- [x] **I02 —** Modelados estados/versionamento para reconciliação, evidência, proposta, decisão, divergência e vínculo externo; contrato em `contracts/reconciliation.md` e migration 11.
- [x] **I03 —** Aprovação humana separada do proponente; evidência, proposta e decisão vinculadas ao hash externo; anexar evidência, atualizar snapshot e registrar readback comparam o hash corrente esperado sob lock; vínculos pendentes bloqueiam mutações e reversões irmãs; reversão exige hash novo; falha após aplicação é rejeitada; teto global e redução da alocação protegidos no banco.
- [x] **I04 —** Rotas REST de criação/atualização/leitura de conciliação e vínculo implementadas com scopes; consumidor registra aplicação/readback, sem cliente ou escrita direta ao CONGRES.

**Fronteira indicativa de escrita:** reconciliation, external_links, migrations/reconciliation. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** CI da PR [#47603878977](https://github.com/A1b3rt0M3rcad0/recursus/actions/runs/47603878977) PASS em `d9e3aa702d67db84fc63b2f5efa0cff7d9eb1165`; os jobs `application` e `secrets` passaram. CI pós-merge [#47604564887](https://github.com/A1b3rt0M3rcad0/recursus/actions/runs/47604564887) PASS em `master` no merge SHA `1e04be7be9fb3f6be324ccf8d5d2e105fc6896f4`.
- [x] **T02 —** `go test ./internal/domain/reconciliation ./internal/transport/httpapi ./internal/infra/postgres`, `go vet` nos mesmos pacotes e `go build -o /tmp/recursus-r022-smoke ./cmd/reconciliation-smoke` passaram. Smoke Postgres passou com CAS para refresh, resultado e evidência, rejeição de evidência irmã atrasada, proteção de reserva, reversão, concorrência, idempotência e isolamento. Fixtures sintéticas; nenhuma origem externa foi chamada.

Proposta ≠ aprovação, stale, teto, idempotência, cross-tenant, falha parcial, revoke.

## Smoke e evidência
- [x] **S01 —** Smoke Postgres sintético passou localmente e nos CI #47603878977/#47604564887: `PASS: reconciliation proposal, shared-snapshot refresh/result/evidence CAS, stale sibling evidence rejection, approval invalidation, pending-link protection, fresh reversal snapshots, stale-result reservation protection, sibling reversal race rejection, post-apply failure rejection, allocation ceiling reduction guard, idempotency, readback, reversal, tenant isolation and concurrent allocation ceiling`. Nenhuma origem externa foi chamada.

Criar proposta sintética, aprovar como humano, registrar vínculo e readback.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [x] Decisão autenticada, reversível e historicamente rastreável.
- [x] Testes específicos executados e evidenciados, sem regressões.
- [x] Lint/build/CI aprovados; documentação e contratos atualizados.
- [x] **Q01 —** Revisão independente de Standards PASS no HEAD `d9e3aa702d67db84fc63b2f5efa0cff7d9eb1165`.
- [x] **Q02 —** Revisão independente de Spec PASS no HEAD `d9e3aa702d67db84fc63b2f5efa0cff7d9eb1165`.
- [x] **Q03 —** PR #55 Ready, checks verdes, base `ca38f001a80373224de1ebfbe275bcca3e8b36df` e head `d9e3aa702d67db84fc63b2f5efa0cff7d9eb1165` registrados.

## Integração e encerramento (exclusivo do orquestrador)
- [x] **M01 —** Autorização humana explícita registrada; base/head, checks e revisões independentes conferidos no HEAD da PR.
- [x] **M02 —** PR #55 mergeada em `master`; merge SHA `1e04be7be9fb3f6be324ccf8d5d2e105fc6896f4`, `2026-12-06T03:41:50Z`.
- [x] **M03 —** CI pós-merge #47604564887 PASS em `master` no merge SHA, incluindo testes, migrações, smoke de reconciliação, readiness e smokes integrados.
- [ ] **M04 —** Issue #24 fechada e checkbox correspondente em #2 marcado. O card Project v2 não foi atualizado/read back: integração retornou `Resource not accessible by integration`; estado Done sem confirmação.

**Limite registrado:** o card Project v2 não foi marcado porque a integração não tem acesso/readback. A issue #24 foi encerrada e o checkbox do epic #2 atualizado após CI e validação pós-merge aprovados.

## Fora de escopo
Tickets posteriores, alterações em sistemas externos não autorizadas e qualquer publicação de dados internos.
