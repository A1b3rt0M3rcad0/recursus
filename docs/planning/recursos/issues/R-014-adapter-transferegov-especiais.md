# R-014 — Adapter Transferegov Especiais

**Dependências:** R-002, R-008, R-012, R-013 (capability de ingestão pública do source core)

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
- [ ] **I02 —** Importador lê e valida a cadeia completa `Link`, rejeita `rel=next` com destino malformado e só publica após staging, respeitando limites de páginas, bytes e registros; worker/core exige autorização/schema/licença/cobertura e catálogo verificados, e filtro de exercício só aceita quatro dígitos ASCII. A capability pública `source_operator` da R-013 está integrada em `ad80591db6857d540674571b0f0b3f1548f6d36e`. Endpoint, filtro, cursor/watermark, paginação real e recorte autorizado seguem sem prova oficial (P04/P24 CONNECT 403 antes de TLS), portanto I02 permanece aberto.
- [x] **I03 —** Mapeamento candidato dos cinco datasets, valores em BRL exatos e separados, IDs/referências textuais, locator por página/linha, URL sanitizada e metadata ETag/Last-Modified. Schema e semântica reais seguem sem verificação.
- [ ] **I04 —** `ReconcileReferences` preserva links e só classifica linked/orphaned/ambiguous com dois manifests verificados e completos; não persiste o relatório nem lê snapshots FED-01/FED-02 do core. A conciliação operacional permanece pendente.

**Fronteira indicativa de escrita:** adapters/transferegov_especiais. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** Testes sintéticos do parser, coleção paginada, importador/core e handler; comandos e resultados em `Execução e evidências`.
- [x] **T02 —** Falha de página posterior, `rel=next` malformado, parâmetros Link quoted-string sem cursor falso, aspas sem fechamento e delimitadores angulares extras sem publicação; ciclo de cursor, limites globais, filtro/path inseguros, status/retry sanitizados, publicação idempotente, tenant inválido, partição fora de quatro dígitos ASCII, snapshots incompletos/ambíguos, escapes JSON surrogate sem par e U+0000 incompatível com jsonb sem batch cobertos. Smoke oficial segue separado e não executado.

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
- Branch: `feat/R-014-transferencias-especiais`; HEAD publicado antes das correções Q01: `753fbe42db28f9abc5e994ea95c85639dcdad628`; base: `ccef8e8c40b7c75b17dc5c2419f29f6e3384efb8`; PR draft: #47.
- Q01 independente encontrou e registrou quatro findings corrigíveis: autorização pública depende do source core de R-013; município de origem era mapeado para o campo normalizado reservado; UTF-8 inválido podia ser substituído silenciosamente; tipos declarados no schema candidato não eram aplicados. Correções locais aplicam o município apenas como `source_municipality_code`, rejeitam bytes UTF-8 inválidos, validam os tipos declarados e permitem a partição scheduler `all` sem filtro de exercício. A capability pública de R-013 já foi mergeada; a revisão deve reavaliar o HEAD atualizado e o novo batch por página.
- Após as correções: `go test ./internal/adapters/transferegov_especiais ./internal/application/fed02 ./cmd/worker` PASS em Go 1.27.4 Alpine. A CI hospedada PASS anterior é do SHA `753fbe42db28f9abc5e994ea95c85639dcdad628`, antes das correções; não serve como recibo do HEAD atual.
- Nova mudança: `fed02.Importer` publica em lote uma vez por página e compartilha o corpo raw da página entre as observações. O teste sintético agora usa dois registros na mesma página e verifica uma chamada batch com o raw completo. `go test ./internal/application/fed02 ./internal/adapters/transferegov_especiais` PASS em Alpine; a integração worker/core e a suíte completa serão reexecutadas após atualizar a branch para incluir R-013.
- O worker FED-02 aceita `PartitionKey == "all"` com query vazia, necessário para os jobs públicos agendados; partições anuais mantêm o filtro configurado. O parser conserva `municipality_ibge_code` como `source_municipality_code` e recusa tipos diferentes do contrato candidato.
- `go test ./...`: PASS no container Go 1.27.4 Alpine, CGO desativado.
- `go vet ./cmd/... ./internal/...`: PASS no container Go 1.27.4 Alpine.
- `python3 docs/sources/validate_discovery.py`: PASS (13 manifests, 39 candidates, 117 registros sintéticos).
- `python3 -m unittest discover -s docs/sources -p 'test_*.py' -v`: PASS (16 testes); `docker compose --env-file .env.example -f compose.yaml config --quiet`: PASS; `git diff --check`: PASS.
- A tentativa de `make go-lint go-test go-build docs-check` com Go 1.27.4 Bookworm parou antes de executar por falta de espaço ao registrar a camada Docker (`no space left on device`). A suíte completa acima foi executada em Alpine; os checks hospedados do PR ainda precisam validar o HEAD publicado.
- Os testes usam apenas fixtures/HTTP sintéticos; nenhum endpoint ou payload do Transferegov foi consultado.
- `python3 scripts/harness.py doctor`: falha: fontes e ferramentas do harness ausentes. `python3 scripts/harness.py bootstrap`: falha antes de instalar por falta de Rust/Cargo >=1.91. Graphify/Ponytail locais não disponíveis; pesquisa foi delimitada por `rg` e arquivos originais.
- P04/P24: CONNECT 403 do proxy antes de TLS, sem resposta observável do host Transferegov. S01, schema, licença, filtros e coverage oficiais continuam pendentes.
- A revisão independente Q01 no HEAD `d2678827a4025fb6e7e35a9c935e7b8fce79671e` identificou dois riscos de integridade: `rel="next"` com destino sem `<...>` era tratado como fim da cadeia; e `encoding/json` substitui escape surrogate sem par por U+FFFD apesar de UTF-8 válido. As correções são implementadas no código candidato: detectar a relação antes de validar o alvo, rejeitar paginação malformada e validar pares surrogate antes do decode.
- Regressões adicionadas: `TestImporterRejectsMalformedNextLinkWithoutPublishing` verifica duas páginas e zero batches quando o segundo `rel=next` tem destino malformado; `TestStreamJSONRecordsRejectsUnpairedJSONSurrogatesBeforeMapping` cobre surrogates alto/baixo sem par, zero registros emitidos e par válido preservado.
- A rechecagem Q01 encontrou também partição `2abc` aceita como ano e U+0000 permitido em strings JSON, que poderia falhar em PostgreSQL `jsonb` após publicar linhas anteriores do batch. O worker agora exige quatro dígitos ASCII; o parser rejeita U+0000 em chaves e valores JSON aninhados; regressões de worker, parser e importer asseguram nenhuma publicação/emissão parcial.
- A revisão Q01 do HEAD `2ab365933f93f663cba54ed2ccdc0233231df1d7` identificou que `title="archive; rel=next"` podia virar uma relação falsa e seguir uma página não declarada. A leitura de listas e parâmetros `Link` agora respeita quoted-string e escapes; `TestNextPageCursorParsesQuotedLinkParameters` cobre título com ponto-e-vírgula, aspas escapadas e `rel=next` real.
- A revisão Q01 do HEAD `36a249e5fcfc1bf3609ba5c9080d01b978b74f91` encontrou que aspas sem fechamento em um `Link` combinado podiam ocultar um `rel=next` real; o parser agora rejeita quoted-string/alvo incompletos com `ErrInvalidPagination`. `TestNextPageCursorParsesQuotedLinkParameters` e `TestImporterRejectsUnterminatedLinkTitleWithoutPublishing` cobrem erro e ausência de publicação.
- A revisão Q01 do HEAD `04b52585989152e4bf82840b4904ba0ef51247d3` encontrou que um `>` extra após o alvo Link era ignorado; o parser agora rejeita `<` aninhado e `>` sem par, e `TestImporterRejectsMalformedLinkBracketsWithoutPublishing` garante erro sem batch.
- Revalidação local após os sete findings: `go test ./cmd/worker ./internal/adapters/transferegov_especiais ./internal/application/fed02` e `go test ./...`, `go vet ./cmd/... ./internal/...`, `go build ./cmd/...` PASS em Go 1.27.4 Alpine. `make docs-check` PASS (13 manifests, 39 candidates, 117 registros sintéticos, 18 testes Python); manifesto, Docker Compose config e `git diff --check` PASS. CI hospedada e revisões Q01/Q02 do novo HEAD commitado ainda serão renovadas.
