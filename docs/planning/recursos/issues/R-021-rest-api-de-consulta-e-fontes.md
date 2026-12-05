# R-021 — REST API de consulta e fontes

**Dependências:** R-006, R-020  
**Specs:** specs/07-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 9 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
REST API de consulta e fontes. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Implementar OpenAPI, list/detail/summary/sources, paginação, erros e export; contratos de domínio específicos.

## Implementação
- [ ] **I01 — Preparação:** base/head, dependências mergeadas, worktree exclusiva, contrato e escopo registrados no card.
- [x] **I02 —** `GET /v1/amendments`, `GET /v1/amendments/{amendmentID}`, `GET /v1/summary`, `GET /v1/sources` e `GET /v1/amendments/export.csv`; contrato versionado em `contracts/openapi.v1.json`.
- [x] **I03 —** `funding:read` obrigatório e auditado; filtros estritos, limite 1–100, cursor, escopo municipal derivado da claim, erros padronizados, catálogo e export sem metadata/raw; CSV neutraliza células de fórmula.
- [x] **I04 —** Testes do schema, autorização/território, erros, CSV, metadata e smoke Postgres verificam paridade do resumo com a query canônica; sem retorno de artefatos brutos.

**Fronteira indicativa de escrita:** interfaces/rest, OpenAPI. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** `make GO_DOCKER_ARGS='-e GOPROXY=off' NPM_CACHE=/workspace/recursos-wt-R-020/.cache/npm ci` PASS; inclui `go test -race ./cmd/... ./internal/...`, lint/vet, build, web test/build, auditoria, documentação e migrações.
- [x] **T02 —** Testes cobrem scope `funding:read`, claim municipal, denial/audit, parâmetros desconhecidos/repetidos, detail fora do escopo, export CSV contra formula injection, redaction de metadata e paginação de fontes. `make query-smoke` PASS exercitando rotas com PostgreSQL sintético e paridade dos KPIs.

Schema request/response, scopes, filtros, ordenação, limites, export seguro.

## Smoke e evidência
- [x] **S01 —** `make query-smoke` PASS no HEAD local; fixtures sintéticas exercitam list/detail/summary/source/CSV, filtro territorial, KPI e redaction.

Execução integral local: `make GO_DOCKER_ARGS='-e GOPROXY=off' NPM_CACHE=/workspace/recursos-wt-R-020/.cache/npm ci` terminou com exit code 0 no HEAD local; `sha256sum -c MANIFEST.sha256` PASS em `docs/planning/recursos`; `git diff --check` PASS. A validação REST é sintética, sem alegação de integração com fontes oficiais.

Consultar recorte e reproduzir KPI na API.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [x] Contrato documentado e validado; sem retorno de raw privado não autorizado.
- [x] Testes específicos executados e evidenciados, sem regressões.
- [x] Lint/build/CI locais aprovados; documentação e contratos atualizados. CI hospedado e gates de revisão permanecem para a PR.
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
