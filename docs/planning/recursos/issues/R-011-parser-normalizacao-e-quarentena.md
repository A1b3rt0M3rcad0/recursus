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
- [x] **I01 — Preparação:** base `fee65a7f603b623c0c361398c3a2750b57bc330c`; dependências #9/#11/#12 fechadas; worktree exclusiva `/workspace/recursos-wt-R-011`, branch `feat/R-011-parser-normalization-quarantine`; specs 04/05 e contratos de ingestão conferidos.
- [x] **I02 —** Implementar leitura CSV/XLSX/JSON com limites, encoding, moeda/data, IDs string e versões de layout. `internal/ingest` implementa os três formatos, parsing limitado e layouts explícitos.
- [x] **I03 —** Validar e colocar erros em quarentena com referência à linha/artefato; não corrigir silenciosamente. `internal/ingest` mantém erros por linha e amostra estrutural sem valores de origem.
- [x] **I04 —** Implementar preview/commit de import manual, proteção de arquivos e reprocessamento idempotente. `internal/application/sources/manual_import.go` e migration 000008 registram preview, transição única de commit, raw protegido e reprocessamento por versão de mapping.

**Fronteira indicativa de escrita:** parsers, quarantine, manual-import. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** `go test -race ./cmd/... ./internal/...` passou em todos os pacotes; `go vet ./cmd/... ./internal/...` e `go build ./cmd/...` passaram. A suíte de ingestão cobre zeros à esquerda, datas inválidas/ambíguas, colunas duplicadas e limites XLSX.
- [x] **T02 —** A suíte Go e o smoke HTTP passaram nos casos negativos: quarentena por data inválida, reimportação/commit repetidos, limite de upload, isolamento cross-tenant e bloqueio de preview público sem papel admin.

Fixtures de zeros à esquerda, data ambígua, colunas duplicadas, zip bomb, null vs zero.

## Smoke e evidência
- [x] **S01 —** `sh scripts/source-artifact-smoke.sh` passou contra a API reconstruída com a migration 000008. O smoke verificou CSV (2 aceitas, 1 em quarentena), report estrutural sem valores de origem, checksum e bytes raw, reprocessamento, commit repetido idempotente, previews JSON/XLSX, isolamento/auditoria e limite de upload (HTTP 413 em `max+1`). Fixtures são sintéticas. O limite do smoke é 4 KiB para permitir o XLSX de teste, e o caso oversized continua no limite + 1.

Reimportar mesmo arquivo e conferir report de linhas.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [x] Nenhuma perda silenciosa; raw reprocessável e linhas inválidas rastreáveis.
- [x] Testes específicos executados e evidenciados, sem regressões locais.
- [x] Lint/build/CI aprovados; documentação e contratos atualizados. Application CI passou na PR #44; o recibo foi atualizado e a execução final será revalidada no HEAD corrente.
- [x] **Q01 —** Revisão independente de Standards aprovou a remoção do lock nas linhas append-only com lock da linha-pai e o limite de 4 KiB no smoke; sem achados pendentes.
- [x] **Q02 —** Revisão independente de Spec confirmou o contrato de commit idempotente, o fluxo CSV/XLSX/JSON e o caso max+1; sem lacunas de aceite.
- [x] **Q03 —** PR #44 pronta para review; corpo da PR registra base/head e evidências; CI obrigatório será reexecutado após esta atualização do recibo.

## Integração e encerramento (exclusivo do orquestrador)
- [ ] **M01 —** Autorização humana explícita para esta PR e HEAD SHA registrada; base conferida e nenhum check/review obsoleto.
- [ ] **M02 —** Merge commit confirmado na branch padrão; registrar PR, merge SHA e horário.
- [ ] **M03 —** Validação pós-merge na branch padrão (testes/smoke aplicáveis), resultado e evidência registrados.
- [ ] **M04 —** Sub-issue encerrada, checkbox correspondente na issue principal marcado e card Kanban em Done, com readback.

**Regra:** o implementador não marca M01–M04, não faz merge e não fecha issue. Se o gate não passar, manter card aberto; comunicar bloqueio. Use `Refs #<child>` na PR, sem `Closes/Fixes` automático.

## Fora de escopo
Tickets posteriores, alterações em sistemas externos não autorizadas e qualquer publicação de dados internos.
