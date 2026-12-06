# R-013 — Adapter CGU Portal da Transparência

**Dependências:** R-002, R-008, R-012  
**Specs:** specs/03-*, specs/04-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 7 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Adapter CGU Portal da Transparência. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Implementar FED-01, CSV histórico e API pontual quando autorizada; mapear emenda/favorecido/documento, recortes e cobertura.

## Implementação
- [x] **I01 — Preparação:** base `08d682fbe92e831fb8af8af3f0fd0c4e09834dad`; dependências #4, #10 e #14 fechadas; worktree `/workspace/recursos-wt-R-013`, branch `feat/R-013-adapter-cgu`; contrato e limitações FED-01 registrados na issue/PR. Project v2 continua inacessível à integração.
- [x] **I02 —** Importador CSV, cliente API pontual e `SyncHandler` integrados ao serviço core; o worker requer autorização/schema/licença/cobertura verificados, endpoints confirmados e credencial configurada antes do registro.
- [ ] **I03 —** Mapear emenda, favorecido, documento e eventos com IDs/recortes, preservando original e cobertura.
- [x] **I04 —** Paginação `Link` same-origin, locators por página/linha, retificações por chave estável e deduplicação pelo core; testes sintéticos confirmam datasets independentes sem multiplicação por junção.

**Limitação I03:** não há amostra, schema nem endpoint oficial observável. O adapter preserva autoria como rótulo de origem e não infere `financial_event`, estágio de pagamento, mandato ou identidade canônica. Cobertura permanece `unknown`.

**Fronteira indicativa de escrita:** adapters/cgu. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** No HEAD atual: `go test ./...`, `go vet ./...`, `go build ./cmd/...`, `make schema-migration-test` (v1→v13), `make docs-check` (13 manifests, 18 testes), `sha256sum -c MANIFEST.sha256`, Compose config e `git diff --check`: PASS. CI hospedado do commit final ainda precisa concluir race/web/smokes.
- [x] **T02 —** Testes negativos de página posterior, autorização da service account, limites do staging e capability RLS; regressões cobrem query hash, CSV streaming, UTF-8 inválido, destinos `rel=next` conflitantes/malformados e partição `all`.

Contract fixtures, paginação, retificação, joins sem duplicidade.

## Smoke e evidência
- [ ] **S01 —** Executar o smoke descrito abaixo, no HEAD da PR, com resultado observável e evidência sanitizada.

Importar recorte oficial autorizado e conferir 3 registros.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

**Bloqueio S01:** P02/P03 receberam CONNECT 403 antes de TLS; schema, licença, endpoints e credencial permanecem indisponíveis neste ambiente. Nenhum registro oficial foi importado ou apresentado como fixture.

## Critérios de aceite
- [ ] Cobertura registrada, dados federais e documentos pesquisáveis; fallback marcado.
- [ ] Testes específicos executados e evidenciados, sem regressões.
- [ ] Lint/build/CI aprovados; documentação e contratos atualizados.
- [x] **Q01 —** PASS em `85859aadb9d5d976dace27662bb6c3a1f07f761e`; achados de auditoria, tenant/partição, batch, UTF-8 e links `rel=next` resolvidos. O smoke oficial permanece um gate separado.
- [x] **Q02 —** PASS para escopo candidato em `85859aadb9d5d976dace27662bb6c3a1f07f761e`; streaming CSV, provenance por hash e regressão de paginação confirmados. S01 e mapeamento oficial seguem pendentes.
- [ ] **Q03 —** PR individual pronta, checks obrigatórios verdes, recibo de evidências com base/head SHA.

## Integração e encerramento (exclusivo do orquestrador)
- [ ] **M01 —** Autorização humana explícita para esta PR e HEAD SHA registrada; base conferida e nenhum check/review obsoleto.
- [ ] **M02 —** Merge commit confirmado na branch padrão; registrar PR, merge SHA e horário.
- [ ] **M03 —** Validação pós-merge na branch padrão (testes/smoke aplicáveis), resultado e evidência registrados.
- [ ] **M04 —** Sub-issue encerrada, checkbox correspondente na issue principal marcado e card Kanban em Done, com readback.

## Execução e evidências — 2026-12-06
- Revisão independente no HEAD `08af003de31d88257cd9a230c11e18a61c1ab0a7`: Q02 PASS para escopo candidato e confirmou correções de streaming CSV e hash de filtros; Q01 encontrou que alvo `rel=next` malformado também deveria ser rejeitado. A correção recebeu teste de regressão.
- Correções nesta árvore: migração de auditoria aceita `worker` somente para `service_account`; worker usa `FED01_AUTOMATION_TENANT_ID` para claims sem tenant e não aplica filtro quando a partição é `all`; `IngestBatch` grava o raw uma vez e compartilha o blob entre registros; CSV é stageado em arquivo privado e analisado em fluxo; query inicial da API é preservada na cobertura por SHA-256; parser rejeita UTF-8 inválido e paginação rejeita destinos `rel=next` conflitantes. `R-014` recebeu o mesmo suporte à partição `all`.
- Testes executados nesta árvore: `go test ./...`, `go vet ./...` e `go build ./cmd/...` PASS em `golang:1.27.4-alpine`; pacote `cgu` e integração `fed01` passaram de novo após a correção adicional de paginação. `make schema-migration-test`, `make docs-check`, Compose config, checksum e `git diff --check` PASS.
- P02/P03 continuaram retornando CONNECT 403 antes de TLS. Endpoint, schema, licença, cobertura oficial e credencial não foram verificados; nenhum registro oficial foi importado. S01 e a parte oficial de I03 permanecem pendentes, sem evidência para fechar a issue.
- Q01 e Q02 PASS no HEAD final `85859aadb9d5d976dace27662bb6c3a1f07f761e`, para a capacidade candidata. O smoke oficial, schema/licença/endpoints verificados, cobertura oficial e a parte oficial de I03 permanecem pendentes; a issue não está pronta para encerramento.

**Regra:** o implementador não marca M01–M04, não faz merge e não fecha issue. Se o gate não passar, manter card aberto; comunicar bloqueio. Use `Refs #<child>` na PR, sem `Closes/Fixes` automático.

## Fora de escopo
Tickets posteriores, alterações em sistemas externos não autorizadas e qualquer publicação de dados internos.
