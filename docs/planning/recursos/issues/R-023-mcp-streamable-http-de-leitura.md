# R-023 — MCP Streamable HTTP de leitura

**Dependências:** R-021  
**Specs:** specs/07-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 10 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
MCP Streamable HTTP de leitura. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Implementar tools list/get/summary/source, structuredContent/fallback, scopes e limites, cliente de smoke.

## Implementação
- [x] **I01 — Preparação:** base `master` `1e04be7be9fb3f6be324ccf8d5d2e105fc6896f4`, dependência #23 fechada, worktree `/workspace/recursos-wt-R-023`, branch `feat/R-023-mcp-streamable-read`; contrato e escopo em `specs/07-api-mcp.md` e `contracts/mcp-tools.json`. Project v2 sem acesso/readback do cartão.
- [x] **I02 —** Endpoint stateless `/mcp` com handshake oficial Streamable HTTP, `tools/list` e `tools/call` de leitura; protocolo fixado em `2026-07-28`.
- [x] **I03 —** Quatro tools usam schemas de entrada estritos e output schemas tipados, `funding:read`, cursores/limites REST, `structuredContent` e fallback JSON. Middleware audita sucesso e erro de tool, inclusive rejeição do schema pelo SDK, sem gravar argumentos.
- [x] **I04 —** MCP e REST usam o mesmo serviço canônico de consulta/fontes e a mesma regra de território; cliente oficial do SDK comprovou paridade de pesquisa, resumo, detalhe e fontes com fixtures sintéticas.

**Fronteira indicativa de escrita:** interfaces/mcp/read. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** Em `golang:1.27.4-alpine`, `GOPROXY=off`: `go test ./cmd/... ./internal/...`, `go vet ./cmd/... ./internal/...` e `go build ./cmd/...` passaram; `make docs-check` passou (13 manifests, 39 candidatos, 117 registros sintéticos e 16 testes). O pacote MCP foi repetido sem cache após adicionar validação explícita dos schemas de entrada/saída e auditoria de schema inválido.
- [x] **T02 —** Cliente SDK confirmou 401 sem token, 403 sem `funding:read`, rejeição de propriedades desconhecidas e limite acima de 100 antes de acessar a query; claim municipal assinada substituiu município do cliente; metadados operacionais de fonte não foram expostos; chamadas inválidas foram auditadas sem payload.

Handshake, tools/list, tools/call, validação JSON Schema e escopos.

## Smoke e evidência
- [x] **S01 —** Cliente oficial `mcp.NewClient` sobre `httptest` pesquisou emenda, leu detalhe, resumo e fontes no mesmo recorte e comparou respostas com REST. Fixture totalmente sintética; não houve chamada a fonte externa nem ambiente real.

Cliente MCP pesquisa emenda, detalhe e fonte no mesmo recorte.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [x] Paridade REST/MCP para dados e cobertura.
- [x] Testes específicos executados e evidenciados, sem regressões.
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
