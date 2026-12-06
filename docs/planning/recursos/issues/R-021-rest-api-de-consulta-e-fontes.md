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
- [x] **I01 — Preparação:** base `ff6f48d5d5a7e4bca00a63c2a17b4254d49d7618` contém os merges #8 e #22 e CI pós-merge PASS; worktree exclusiva `/workspace/recursos-wt-R-021`; branch `feat/R-021-rest-query-sources`; contrato/escopo revisados. Project v2 sem acesso para atualizar/readback do card.
- [x] **I02 —** `GET /v1/amendments`, `GET /v1/amendments/{amendmentID}`, `GET /v1/summary`, `GET /v1/sources` e `GET /v1/amendments/export.csv`; contrato versionado em `contracts/openapi.v1.json`.
- [x] **I03 —** `funding:read` obrigatório e auditado; filtros estritos (IBGE, esfera, exercício, autor, organização, texto, modalidade, status, beneficiário, objeto, datas, fonte e atualização da emenda ou alocação visível), limite 1–100, cursor, território da claim, erros com `details`, catálogo com cobertura e export sem metadata/raw; CSV neutraliza fórmulas.
- [x] **I04 —** OpenAPI 3.1 validado com kin-openapi; testes cobrem rotas/schemas, autorização/território, filtros, erros HTTP incluindo 500, CSV, metadata/cobertura e smoke Postgres de paridade com a query canônica; sem retorno de artefatos brutos.

**Fronteira indicativa de escrita:** interfaces/rest, OpenAPI. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** Em Docker `golang:1.27.4-bookworm`, `GOPROXY=off`: `go test ./internal/application/queries ./internal/application/sources ./internal/infra/postgres ./internal/transport/httpapi ./cmd/query-smoke` PASS; `make query-smoke` PASS; `DOCKER_HOST=unix:///var/run/docker.sock make GO_DOCKER_ARGS='-e GOPROXY=off' NPM_CACHE=/workspace/recursos-wt-R-020/.cache/npm ci` PASS (exit 0) no candidato local.
- [x] **T02 —** Testes cobrem scope `funding:read`, claim municipal, denial/audit, filtros inválidos e dedicados, detalhe fora do escopo, metadata/cobertura, export com BOM/metadados, formula injection e OpenAPI 3.1.

Schema request/response, scopes, filtros, ordenação, limites, export seguro.

## Smoke e evidência
- [x] **S01 —** `make query-smoke` PASS em PostgreSQL; fixtures sintéticas exercitam list/detail/summary/source/CSV, BOM e conteúdo dos metadados (corte, BRL, filtros normalizados e cobertura), filtro territorial, KPI/redaction, proveniência canônica positiva/negativa e atualização de alocação visível. Proteção contra fórmula é coberta por teste unitário HTTP, não pelo smoke.

Execução de `make query-smoke` PASS com PostgreSQL isolado, exercitando filtros individuais e combinados, rotas REST, catálogo/cobertura, BOM e conteúdo dos metadados do CSV, território, atualização de alocação visível e paridade do KPI. A proteção contra fórmulas é confirmada por teste HTTP unitário. A validação é sintética, sem alegação de integração com fontes oficiais.

Consultar recorte e reproduzir KPI na API.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [x] Contrato documentado e validado com kin-openapi/OpenAPI 3.1; sem retorno de raw privado não autorizado.
- [x] Testes específicos executados e evidenciados, sem regressões.
- [x] Lint/build/CI locais aprovados no candidato local; documentação e contratos atualizados. CI hospedado #47582052514 também passou integralmente no HEAD `c0eb9407513a2413364d4b8a67cf228c2546198e`; checks `application` e `secrets` PASS.
- [x] **Q01 —** Rechecagem Standards independente PASS no HEAD `c0eb9407513a2413364d4b8a67cf228c2546198e`; dois achados P2 resolvidos, sem P1/P2 restante.
- [x] **Q02 —** Rechecagem Spec independente PASS no HEAD `c0eb9407513a2413364d4b8a67cf228c2546198e`; recibo do smoke CSV alinhado aos campos realmente validados.
- [x] **Q03 —** PR #54 está Ready for review, checks hospedados verdes e recibos registram base/head completos; validador independente confirmou PASS no HEAD `c0eb9407513a2413364d4b8a67cf228c2546198e`.

## Integração e encerramento (exclusivo do orquestrador)
- [ ] **M01 —** Autorização humana explícita para esta PR e HEAD SHA registrada; base conferida e nenhum check/review obsoleto.
- [ ] **M02 —** Merge commit confirmado na branch padrão; registrar PR, merge SHA e horário.
- [ ] **M03 —** Validação pós-merge na branch padrão (testes/smoke aplicáveis), resultado e evidência registrados.
- [ ] **M04 —** Sub-issue encerrada, checkbox correspondente na issue principal marcado e card Kanban em Done, com readback.

**Regra:** o implementador não marca M01–M04, não faz merge e não fecha issue. Se o gate não passar, manter card aberto; comunicar bloqueio. Use `Refs #<child>` na PR, sem `Closes/Fixes` automático.

## Fora de escopo
Tickets posteriores, alterações em sistemas externos não autorizadas e qualquer publicação de dados internos.

## Rechecagem de qualidade
- Q01 encontrou que o CSV precisava registrar corte, cobertura, filtros e moeda e incluir BOM UTF-8. O CSV agora inicia com BOM e uma linha JSON `# recursus_metadata`; testes conferem os campos. Standards rechecado e aprovado no HEAD `c0eb9407513a2413364d4b8a67cf228c2546198e`.
- Q01 também encontrou que `updated_since` omitia atualização de alocações visíveis e que o contrato não documentava 500. O filtro agora inclui `allocation.updated_at`, há regressão Postgres no smoke e todas as cinco rotas declaram `500 InternalError` associado a `APIError`; Standards rechecado sem achados restantes no HEAD acima.
- Q02 encontrou lacunas de filtros, cobertura do catálogo, `details` em erros e validação real do OpenAPI. Esses itens foram implementados/testados; Spec rechecado e aprovado no HEAD acima.
- O smoke valida BOM, cutoff, BRL, filtros efetivos e cobertura do CSV. Neutralização de fórmula é verificada por teste HTTP unitário. Gitleaks 8.30.1 passou; `.gitleaksignore` contém somente dois fingerprints históricos específicos dos identificadores sintéticos de fixture, agora encurtados.
