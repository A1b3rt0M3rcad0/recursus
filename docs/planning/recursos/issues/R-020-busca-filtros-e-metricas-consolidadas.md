# R-020 — Busca, filtros e métricas consolidadas

**Dependências:** R-012, R-013, R-014, R-015, R-016, R-017, R-018, R-019  
**Specs:** specs/06-*, specs/08-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** #2 · **GitHub:** #22 · **Onda topológica:** 8 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Busca, filtros e métricas consolidadas. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Queries e projeções, filtros territoriais e temporais, busca textual, contagens, saldo condicionado e cobertura.

## Implementação
- [x] **I01 — Preparação:** base `f6ea0c55eef1ae1ff0f74db6fdd3db78f98c9ca6`; worktree `/workspace/recursos-wt-R-020`; branch `feat/R-020-search-filters-metrics`; contrato e escopo registrados. R-012 e R-019 mergeadas; R-013–R-018 seguem em PRs candidatas e suas fontes não são declaradas verificadas.
- [x] **I02 —** Filtros por esfera, UF, município, exercício, organização e autor; busca textual literal sem distinção de acentos/caixa.
- [x] **I03 —** Contagens distintas e valores autorizados/destinados/fases financeiras consolidados dos fatos canônicos; reversões líquidas, período/cobertura, data `as_of` e métricas incompletas sem total enganoso.
- [x] **I04 —** Ordenação keyset por exercício/UUID; cursor versionado e vinculado ao hash dos filtros; autores e alocações projetados sem multiplicar valores; KPIs conferidos com a soma do drill-down.

**Fronteira indicativa de escrita:** queries, metrics, projections. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** `go test -race ./cmd/... ./internal/...` PASS em `make ci`; smoke PostgreSQL `make query-smoke` PASS para filtros, paginação, autoria múltipla, somas, reversão, cobertura completa/parcial, zero e nulo.
- [x] **T02 —** Testes negativos rejeitam filtros/períodos/cursor inválidos e cursor com filtros alterados/conteúdo extra. Smoke conecta como `recursos_api`, exercita escopo territorial e mantém valores nulos sem cobertura completa.

Golden fixture, dupla contagem, multi-autoria, null, período parcial, paginação.

## Smoke e evidência
- [x] **S01 —** `make query-smoke` PASS em fixture inteiramente sintética; métricas autorizada/destinada conciliam com as páginas e fases financeiras ficam separadas.

Comparar drilldown de KPIs com lista e soma canônica.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [x] Indicadores consistentes e reproduzíveis com `as_of`, cobertura e drill-down.
- [x] Testes específicos executados e evidenciados, sem regressões.
- [x] Lint/build/CI aprovados; contrato `contracts/canonical-queries.md` e migração de permissões versionada.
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


## Execução — 2026-12-05

O smoke dedicado executou sob `recursos_api` em PostgreSQL 18.1. Fixture sintética cobre paginação cursor, filtros por esfera/UF/município/exercício/organização/autor, acentos, coautoria, KPI contra drill-down, reversão de pagamento, origem versus local, cobertura completa/parcial, totais zero e ausência de período. A migração 000010 libera apenas leitura da dimensão pública `municipality`; readiness passa a exigir schema v10. `make ci` local passou, incluindo migração v1→v10, demais smokes e `query-smoke`. PR e CI hospedado ainda serão registrados no encerramento. Fontes oficiais R-013–R-018 não foram verificadas nesta issue. Revisões independentes Q01/Q02 e readback do cartão Project v2 ainda pendentes.
