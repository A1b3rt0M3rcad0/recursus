# R-012 — Identidade, deduplicação e precedência

**Dependências:** R-010, R-011  
**Specs:** specs/05-*, specs/06-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 6 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Identidade, deduplicação e precedência. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Implementar aliases, assertions por campo, merge/split auditável, seleção versionada, candidatos e conflitos.

## Implementação
- [x] **I01 — Preparação:** base `master` @ `35f76124e0072ab10dc807dedf79f4d7148dcf00`; #12 e #13 fechadas; worktree `/workspace/recursos-wt-R-012`, branch `feat/R-012-identity-dedup-precedence`; specs 05/06 e fronteira `internal/domain/identity`, assertions/identity migrations confirmadas.
- [x] **I02 —** Resolver equivalência por identificador e namespace, sem fundir registros apenas por semelhança textual. IDs são namespaced; código/ano/jurisdição limitam a equivalência; similaridade textual só cria candidato.
- [x] **I03 —** Registrar afirmações por fonte/campo, regras de precedência versionadas, candidatos, conflitos e retificações. Evidência pública, retificação do mesmo registro, seleção `as_of` e conflito permanecem consultáveis.
- [x] **I04 —** Implementar merge/split auditável e garantir que registros espelhados não inflem totais. Locks transacionais e eventos auditáveis preservam o histórico e a contagem deduplicada.

**Fronteira indicativa de escrita:** identity, deduplication, assertions, migrations/dedup. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** `go test -race ./cmd/... ./internal/...` passou em `make ci`; `sh scripts/geography-migration-test.sh` passou de v1 a v9 com assertions de identidade e precedência.
- [x] **T02 —** Testes negativos de autorização/auditoria, `Idempotency-Key`, escopo de afirmação derivado da observação e política selada após o primeiro uso passaram em `go test` e `scripts/geography-migration-test.sh`.

CGU/TCE mesmo fato, retificação, código mesmo ano diferente jurisdição, objeto igual sem ID não funde.

## Smoke e evidência
- [x] **S01 —** `make identity-smoke` passou no HEAD atual: CGU/TCE espelhados reduzem 200,00 para 100,00; retificação, backfill e conflitos entre fontes/registros da mesma fonte são preservados; jurisdição e similaridade textual não fundem; retries de seleção, merge e split permanecem idempotentes mesmo após backfill e absorção; split restaura 200,00 e recaptura conflitos do grupo novo. Fixture sintética, sem alegação de validação de origem real.

Ingerir fixture sintética de fontes duplicadas e comparar total.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [x] Determinístico com proveniência e conflitos preservados.
- [x] Testes específicos executados e evidenciados, sem regressões.
- [x] Lint/build/CI aprovados; documentação e contratos atualizados.
- [x] **Q01 —** Revisão independente Standards/código PASS após correções, no HEAD do PR; seleção e conflitos repetem o resultado original, ator diferente conflita, e replay de merge/split retorna snapshot depois da absorção. `make identity-smoke` reexecutado pelo reviewer e passou.
- [x] **Q02 —** Revisão independente Spec/aceite PASS no HEAD do PR; escopo/critério alinhados, conflitos recapturados no split e smoke confirmando 0 conflitos atuais no grupo antigo, 1 atual/3 históricos no grupo separado e replay após absorção.
- [x] **Q03 —** PR #45 aberta com base/head SHA, recibo de evidências, e CI remoto `47514799195` passou no HEAD `03f7dfb099ec884a59f38affe43d503587c3fd18`; o check final será repetido para o commit documental deste recibo.

## Integração e encerramento (exclusivo do orquestrador)
- [ ] **M01 —** Autorização humana explícita para esta PR e HEAD SHA registrada; base conferida e nenhum check/review obsoleto.
- [ ] **M02 —** Merge commit confirmado na branch padrão; registrar PR, merge SHA e horário.
- [ ] **M03 —** Validação pós-merge na branch padrão (testes/smoke aplicáveis), resultado e evidência registrados.
- [ ] **M04 —** Sub-issue encerrada, checkbox correspondente na issue principal marcado e card Kanban em Done, com readback.

**Regra:** o implementador não marca M01–M04, não faz merge e não fecha issue. Se o gate não passar, manter card aberto; comunicar bloqueio. Use `Refs #<child>` na PR, sem `Closes/Fixes` automático.

**Nota de execução:** Graphify, Ponytail skill, skills source e demais componentes do harness ausentes no checkout; `doctor` falhou por fontes locais ausentes e `bootstrap` exige Rust/Cargo >=1.91, indisponíveis (`rustc`/`cargo` não instalados). Pesquisa direta delimitada via `rg` e leitura dos arquivos originais usada como fallback.

**Revisões iniciais Q01/Q02:** identificaram escopo assimétrico de emenda, corte temporal `as_of`, checksum CNPJ, conflitos da mesma fonte, lock de assertion/merge, autorização e proveniência das assertions, congelamento de versão de precedência e retry idempotente. Todas as correções foram rechecadas: Q01 Standards PASS e Q02 Spec PASS no HEAD da PR.

**Validação do HEAD de implementação `03f7dfb099ec884a59f38affe43d503587c3fd18`:** `make ci` PASS, incluindo `go test -race ./cmd/... ./internal/...`, lint, vet, builds Go/Web, auditoria npm sem vulnerabilidades altas, 16 testes de documentação, migração de v1 a v9 com assertions de identidade/precedência e smokes de scheduler, core canônico, financeiro e identidade. `make identity-smoke` PASS em execução dedicada; cobre backfill retroativo, replay estável de seleção/conflitos, ator diferente, split com recaptura de conflitos, e replay de merge/split após absorção. `sha256sum -c MANIFEST.sha256` e `git diff --check` PASS. CI remota do HEAD de implementação: run `47514799195` PASS (secrets e application). Q01 e Q02 independentes PASS. Base conferida em `master` `35f76124e0072ab10dc807dedf79f4d7148dcf00`; R-012 sem smoke de origem real (fixture sintética apenas). O usuário autorizou nesta execução integrar as PRs do lote quando CI passar; autorização registrada para PR #45 e HEAD indicado no recibo da PR.

## Fora de escopo
Tickets posteriores, alterações em sistemas externos não autorizadas e qualquer publicação de dados internos.
