# R-011 — Parser, normalização e quarentena

**Dependências:** R-007, R-009  
**Specs:** specs/04-*, specs/05-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 5 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Parser, normalização e quarentena. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Implementar CSV/XLSX/JSON, encoding, datas, moedas, strings ID, schema version e erros; upload manual com preview e commit.

## Implementação
- [ ] **I01 — Preparação:** base/head, dependências mergeadas, worktree exclusiva, contrato e escopo registrados no card.
- [x] **I02 —** Implementar leitura CSV/XLSX/JSON com limites, encoding, moeda/data, IDs string e versões de layout. `internal/ingest` implementa os três formatos, parsing limitado e layouts explícitos.
- [x] **I03 —** Validar e colocar erros em quarentena com referência à linha/artefato; não corrigir silenciosamente. `internal/ingest` mantém erros por linha e amostra estrutural sem valores de origem.
- [x] **I04 —** Implementar preview/commit de import manual, proteção de arquivos e reprocessamento idempotente. `internal/application/sources/manual_import.go` e migration 000008 registram preview, transição única de commit, raw protegido e reprocessamento por versão de mapping.

**Fronteira indicativa de escrita:** parsers, quarantine, manual-import. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [ ] **T01 —** Testes de contrato/unitários/integração pertinentes: executar os casos abaixo, registrar comandos e resultados.
- [ ] **T02 —** Testes negativos, fronteiras de autorização e regressão dos fluxos afetados; justificar N/A com evidência, não marcar teste não executado como verde.

Fixtures de zeros à esquerda, data ambígua, colunas duplicadas, zip bomb, null vs zero.

## Smoke e evidência
- [ ] **S01 —** Executar o smoke descrito abaixo, no HEAD da PR, com resultado observável e evidência sanitizada.

Reimportar mesmo arquivo e conferir report de linhas.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [ ] Nenhuma perda silenciosa; raw reprocessável e linhas inválidas rastreáveis.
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
