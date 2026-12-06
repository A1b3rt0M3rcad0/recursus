# R-014 — Adapter Transferegov Especiais

**Dependências:** R-002, R-008, R-012  
**Specs:** specs/03-*, specs/04-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** #2 · **GitHub:** #16 · **Onda topológica:** 7 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Adapter Transferegov Especiais. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
FED-02, emendas/planos/repasses, relacionamentos e eventos; filtros e cursor reais.

## Implementação
- [x] **I01 — Preparação:** base `ccef8e8c40b7c75b17dc5c2419f29f6e3384efb8`; dependências #4, #10 e #14 fechadas; branch `feat/R-014-transferencias-especiais`; worktree `/workspace/recursos-wt-R-014`; contratos/cobertura desconhecida e gates da fonte registrados. Project v2 não está acessível nesta sessão.
- [ ] **I02 —** Importador lê e valida a cadeia completa `Link`, com staging e limites de páginas, bytes e registros; worker/core exige autorização/schema/licença/cobertura e catálogo verificados. Endpoint, filtro, cursor/watermark, paginação real e recorte autorizado seguem sem prova oficial (P04/P24 CONNECT 403 antes de TLS), portanto I02 permanece aberto.
- [x] **I03 —** Mapeamento candidato dos cinco datasets, valores em BRL exatos e separados, IDs/referências textuais, locator por página/linha, URL sanitizada e metadata ETag/Last-Modified. Schema e semântica reais seguem sem verificação.
- [ ] **I04 —** `ReconcileReferences` preserva links e só classifica linked/orphaned/ambiguous com dois manifests verificados e completos; não persiste o relatório nem lê snapshots FED-01/FED-02 do core. A conciliação operacional permanece pendente.

**Fronteira indicativa de escrita:** adapters/transferegov_especiais. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** Testes sintéticos do parser, coleção paginada, importador/core e handler; comandos e resultados em `Execução e evidências`.
- [x] **T02 —** Falha de página posterior sem publicação, ciclo de cursor, limites globais, filtro/path inseguros, status/retry sanitizados, publicação idempotente, tenant inválido e snapshots incompletos/ambíguos cobertos. Smoke oficial segue separado e não executado.

Contrato por endpoint, parcelas, duplicação CGU, checkpoint.

## Smoke e evidência
- [ ] **S01 —** Executar o smoke descrito abaixo, no HEAD da PR, com resultado observável e evidência sanitizada.

Consultar plano e parcela de recorte autorizado; conferir com portal.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [ ] Vínculo emenda/plano/repasse rastreável ou lacuna explícita.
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

## Execução e evidências — 2026-12-06
- Branch: `feat/R-014-transferencias-especiais`; PR draft: #47; base: `ccef8e8c40b7c75b17dc5c2419f29f6e3384efb8`.
- `go test ./...`: PASS no container Go 1.27.4 Alpine, CGO desativado.
- `go vet ./cmd/... ./internal/...`: PASS no container Go 1.27.4 Alpine.
- `python3 docs/sources/validate_discovery.py`: PASS (13 manifests, 39 candidates, 117 registros sintéticos).
- `python3 -m unittest discover -s docs/sources -p 'test_*.py' -v`: PASS (16 testes); `docker compose --env-file .env.example -f compose.yaml config --quiet`: PASS; `git diff --check`: PASS.
- A tentativa de `make go-lint go-test go-build docs-check` com Go 1.27.4 Bookworm parou antes de executar por falta de espaço ao registrar a camada Docker (`no space left on device`). A suíte completa acima foi executada em Alpine; os checks hospedados do PR ainda precisam validar o HEAD publicado.
- Os testes usam apenas fixtures/HTTP sintéticos; nenhum endpoint ou payload do Transferegov foi consultado.
- `python3 scripts/harness.py doctor`: falha: fontes e ferramentas do harness ausentes. `python3 scripts/harness.py bootstrap`: falha antes de instalar por falta de Rust/Cargo >=1.91. Graphify/Ponytail locais não disponíveis; pesquisa foi delimitada por `rg` e arquivos originais.
- P04/P24: CONNECT 403 do proxy antes de TLS, sem resposta observável do host Transferegov. S01, schema, licença, filtros e coverage oficiais continuam pendentes.
