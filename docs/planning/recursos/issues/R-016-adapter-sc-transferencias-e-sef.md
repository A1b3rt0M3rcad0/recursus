# R-016 — Adapter SC Transferências e SEF

**Dependências:** R-003, R-008, R-012  
**Specs:** specs/03-*, specs/04-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 7 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Adapter SC Transferências e SEF. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
SC-01/SC-02, CSV e exportações confirmadas, convênios/portarias e eventos estaduais; fallback manual.

## Implementação
- [x] **I01 — Preparação:** base `04c3296f97549604fc2299997c18a22f4828bbeb`; HEAD de código `dc2f8cf98655cb5dcf6bbc45efb1865032089bc2`; dependências #5, #10 e #14 mergeadas; branch `feat/R-016-sc-transferencias-sef`; worktree exclusiva `/workspace/recursos-wt-R-016`; PR #49; manifests e contratos revisados. Os commits posteriores `a97f3f0` e `efe31c6` alteram apenas recibos/checksums.
- [ ] **I02 —** Implementar SC-01/02 pelos CSV/export confirmados, com suporte a versões por exercício.
- [ ] **I03 —** Mapear convênio/portaria, códigos, repasses e pagamentos em estágios distintos.
- [x] **I04 —** Habilitar import manual auditável quando acesso automatizado não verificado: `candidate-v1` exige preflight, grava fingerprint e opções na auditoria e aplica chaves de adapter antes da deduplicação genérica.

I02 e I03 permanecem pendentes para layouts, chaves e relacionamentos oficiais. O código atual valida apenas CSVs `candidate-v1`; não declara schemas, cobertura ou vínculos de origem como verificados.

**Fronteira indicativa de escrita:** adapters/sc_transferencias, adapters/sef. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** No commit de código `dc2f8cf98655cb5dcf6bbc45efb1865032089bc2`, `go vet -modfile=localvet.mod -mod=readonly ./cmd/... ./internal/...` e `go test -modfile=localvet.mod -mod=readonly ./cmd/... ./internal/...` passaram. O modfile temporário substituiu somente `segmentio/encoding` v0.5.4 e `segmentio/asm` v1.1.3 por checkouts locais das mesmas tags, pois o proxy deste executor bloqueou o download; os arquivos temporários não foram versionados.
- [x] **T02 —** Os testes negativos cobrem layouts e exercícios incompatíveis, datas ambíguas ou divergentes, encoding, tamanho, limite de registros/colunas, chaves entre exercícios, estágios e preflight ausente. `gofmt` e `git diff --check` passaram.

Layout por exercício, codes string, pagamento/repasse distintos.

## Smoke e evidência
- [ ] **S01 —** Executar o smoke descrito abaixo, no HEAD da PR, com resultado observável e evidência sanitizada.

Bloqueio registrado em `docs/sources/network-probes.json`: P28–P32 para SC-01/SC-02 falharam no CONNECT do proxy antes de TLS. Nenhum servidor de origem respondeu; não houve export oficial, licença, cobertura ou chave de relacionamento para executar smoke real.

Importar recorte estadual ou export manual autorizado com metadados.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [ ] Instrumentos estaduais pesquisáveis; anos e lacunas explícitos.
- [x] Testes Go específicos executados e evidenciados no commit de código `dc2f8cf98655cb5dcf6bbc45efb1865032089bc2`.
- [x] Lint/build/CI aprovados para o código do commit `dc2f8cf98655cb5dcf6bbc45efb1865032089bc2`: Application CI run `47631712299` passou em 6m05s, incluindo lint, testes/race, build, audit, migrações, smokes e scan Go, além da validação de documentação. O run `47630311045` falhou no lint por método ausente no mock; corrigido em `be84533`. Commits posteriores só atualizaram recibos/checksums; o estado do CI da ponta da branch fica registrado na issue e na PR.
- [x] **Q01 —** Revisão Standards independente PASS para o código do commit `dc2f8cf`; os commits posteriores alteraram somente recibos/checksums.
- [ ] **Q02 —** Revisão independente PASS para o código candidato do commit `dc2f8cf`; aceite oficial de SC-01/02 segue bloqueado sem export, chaves, cobertura ou smoke de origem.
- [ ] **Q03 —** PR individual pronta, checks obrigatórios verdes, recibo de evidências com base/head SHA.

## Integração e encerramento (exclusivo do orquestrador)
- [ ] **M01 —** Autorização humana explícita para esta PR e HEAD SHA registrada; base conferida e nenhum check/review obsoleto.
- [ ] **M02 —** Merge commit confirmado na branch padrão; registrar PR, merge SHA e horário.
- [ ] **M03 —** Validação pós-merge na branch padrão (testes/smoke aplicáveis), resultado e evidência registrados.
- [ ] **M04 —** Sub-issue encerrada, checkbox correspondente na issue principal marcado e card Kanban em Done, com readback.

**Regra:** o implementador não marca M01–M04, não faz merge e não fecha issue. Se o gate não passar, manter card aberto; comunicar bloqueio. Use `Refs #<child>` na PR, sem `Closes/Fixes` automático.

## Fora de escopo
Tickets posteriores, alterações em sistemas externos não autorizadas e qualquer publicação de dados internos.
