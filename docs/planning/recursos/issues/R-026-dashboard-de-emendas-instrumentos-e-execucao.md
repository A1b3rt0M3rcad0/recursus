# R-026 — Dashboard de emendas, instrumentos e execução

**Dependências:** R-025  
**Specs:** specs/08-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 11 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Dashboard de emendas, instrumentos e execução. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Listagem e detalhes, transferências, eventos, autores, documentos, histórico e filtros/export.

## Implementação
- [x] **I01 — Preparação:** base `a27bbc00b2c89af204941baaa1ce81fdc045b5d9`; dependência #27 mergeada; worktree exclusiva `/workspace/recursos-wt-R-026`, branch `feat/R-026-dashboard-amendments`; specs 08 e contratos de consulta verificados. Project v2 sem readback pela integração.
- [x] **I02 —** Implementar listagens/detalhes de emenda, instrumento, autor, transferências e execução, com rotas de catálogo e links de drill-down.
- [x] **I03 —** Expor documentos e proveniência de observação por entidade/evento, filtros avançados, histórico e export CSV autenticado.
- [ ] **I04 —** Garantir drill-down rastreável e consistência numérica; validar telas com dados sintéticos e recorte autorizado.

**Fronteira indicativa de escrita:** web/funding, web/financial. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** Testes Go, web, Playwright e PostgreSQL específicos executados; resultados registrados no recibo abaixo.
- [x] **T02 —** Casos negativos de escopo municipal/RLS, filtros, paginação, erro 401/403, export autenticado e consistência financeira executados com fixtures sintéticas.

Navegação, paginação, tabela/gráfico consistente, campos ausentes, export.

## Smoke e evidência
- [ ] **S01 —** Executar o smoke descrito abaixo, no HEAD da PR, com resultado observável e evidência sanitizada.

Abrir emenda e seguir destinação→instrumento→evento→fonte.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [ ] Trilha legível e indicadores sem dupla contagem.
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

## Execução candidata — 2026-12-06

- `go test ./...` e `go vet ./cmd/... ./internal/...` passaram em Go 1.27 Alpine; `gofmt -l cmd internal` sem arquivos pendentes.
- Web: `npm run lint`, `npm test` (8 arquivos/25 testes), `npm run build`, `npm audit --audit-level=high` (0 vulnerabilidades) e Playwright Chromium (`test:e2e`, 1 teste) passaram.
- `make docs-check` passou: 13 manifests, 39 candidatos, 117 registros sintéticos e 20 testes Python; `python3 -m json.tool contracts/openapi.v1.json`, `git diff --check` e `make schema-migration-test` (v1→v14) passaram.
- `make query-smoke` passou em PostgreSQL com quatro catálogos, filtros, drill-down, métricas, proveniência e redaction sob fixture sintética. A primeira execução revelou placeholders SQL sem tipo explícito para os catálogos de autores/transferências; o cast foi corrigido e o smoke completo repetido com sucesso.
- `make ci` foi tentado, mas parou antes dos alvos por falta de espaço ao registrar a imagem `golang:1.27.4-bookworm` no daemon Docker; nenhuma imagem ou volume compartilhado foi removido. CI hospedada da PR ainda deve validar o HEAD candidato.
- **S01 bloqueado:** não há recorte/export oficial autorizado fornecido para o smoke real de emenda→destinação→instrumento→evento→fonte. A execução sintética acima não comprova integração de fonte real. Manter issue aberta e integração automática/claim de cobertura real pendentes.
- Project v2 continua inacessível pela integração (`Resource not accessible by integration`); o cartão não foi movido nem lido de volta.
