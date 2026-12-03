# R-008 — Scheduler, fila, checkpoints e sincronização

**Dependências:** R-007  
**Specs:** specs/02-*, specs/04-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 4 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Scheduler, fila, checkpoints e sincronização. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Workers, leases, heartbeat, run_key, partições, retries, quotas, DLQ e métricas de execução.

## Implementação
- [ ] **I01 — Preparação:** base/head, dependências mergeadas, worktree exclusiva, contrato e escopo registrados no card.
- [ ] **I02 —** Implementar SyncRun, partições, cursor/checkpoint, lease/heartbeat e chave idempotente.
- [ ] **I03 —** Implementar retries/backoff, limites/429, DLQ e recuperação após falha sem avançar cursor prematuramente.
- [ ] **I04 —** Expor contagens por execução e preservar snapshot anterior enquanto nova carga não estiver íntegra.

**Fronteira indicativa de escrita:** worker, scheduler, sync, migrations/sync. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [ ] **T01 —** Testes de contrato/unitários/integração pertinentes: executar os casos abaixo, registrar comandos e resultados.
- [ ] **T02 —** Testes negativos, fronteiras de autorização e regressão dos fluxos afetados; justificar N/A com evidência, não marcar teste não executado como verde.

Concorrência, retry 429, falha no commit, cursor, retomada após crash.

## Smoke e evidência
- [ ] **S01 —** Executar o smoke descrito abaixo, no HEAD da PR, com resultado observável e evidência sanitizada.

Simular fonte instável e completar replay sem duplicar.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [ ] Jobs reiniciáveis, contagens auditáveis, snapshot anterior preservado.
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
