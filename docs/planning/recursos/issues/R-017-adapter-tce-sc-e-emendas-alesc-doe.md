# R-017 — Adapter TCE/SC e emendas ALESC/DOE

**Dependências:** R-003, R-008, R-012  
**Specs:** specs/03-*, specs/04-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 7 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Adapter TCE/SC e emendas ALESC/DOE. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
SC-03 a SC-05, exportações e documentos; mapear esfera origem, sede/local, autor e evento, sem replicar fatos.

## Implementação
- [x] **I01 — Preparação:** base `3414e4e123b0f0d705f02fcf41f45f59d3f0c5a1`; dependências #5, #10 e #14 integradas; branch `feat/R-017-tce-sc-alesc-doe`; worktree `/workspace/recursos-wt-R-017`; contratos/manifests SC-03–05 revisados. Project v2 sem acesso nesta sessão.
- [ ] **I02 —** Implementar SC-03–05 por exportações/atos confirmados, preservando filtros, documentos e metadados.
- [x] **I03 —** Mapeamento candidato em `internal/adapters/{alesc,doe,tce_sc,sc_evidence}` preserva autor, esfera, local e datas de referência; schemas permanecem não verificados com dados oficiais (I02 aberto).
- [x] **I04 —** TCE/atos ficam como evidência secundária, sem replicação automática de fatos primários. PDF é armazenado com hash e status sem extração automática validada; nenhuma atribuição de valor é inferida.

**Fronteira indicativa de escrita:** adapters/tce_sc, adapters/alesc, adapters/doe. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** `go test ./...` PASS (`CGO_ENABLED=0`, Go 1.27.4 Alpine), `go vet ./...` PASS, `go build ./...` PASS e `make docs-check` PASS (13 manifests, 39 candidatos, 117 registros sintéticos e 20 testes Python). Checks remotos desta nova revisão ainda pendentes.
- [x] **T02 —** Testes cobrem limites de importação e autorização, bloqueio de ingestão/reprocessamento genérico para SC-03–05, vinculação e hash de PDF, URLs com credenciais/assinatura, filtro sensível e preservação de metadados. `gofmt -l cmd internal` vazio; `git diff --check` PASS.

Deduplicação com fonte primária, export com filtros, PDF textual e metadados.

## Smoke e evidência
- [ ] **S01 —** Executar o smoke descrito abaixo, no HEAD da PR, com resultado observável e evidência sanitizada.

Conferir 3 emendas e uma relação de fornecedor se disponível.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [ ] Evidência TCE/atos rastreável; nenhum scraping não autorizado. Origem continua sem acesso no proxy; nenhum scraping foi habilitado.
- [x] Testes específicos executados localmente e registrados acima, sem regressões na suíte Go.
- [x] Lint/build/CI hospedados aprovados em código `2f659a88f5d0a0fc52da0e6049253d094da5b83e`, HEAD `07a5dab63d8717d839421cd91bdc8345078442db`; Application CI `47642184537` passou em `application` e `secrets`. O recibo atualiza apenas documentação/manifesto.
- [x] **Q01 —** Standards PASS no commit `2f659a88f5d0a0fc52da0e6049253d094da5b83e`; achados resolvidos com regressões e `amendment_code`/`external_key` preservados.
- [x] **Q02 —** PASS no escopo candidato no commit `2f659a88f5d0a0fc52da0e6049253d094da5b83e`; I02 e S01 oficiais permanecem bloqueados por ausência de exports/atos verificáveis e smoke real.
- [ ] **Q03 —** PR individual pronta, checks obrigatórios verdes, recibo de evidências com base/head SHA.

## Integração e encerramento (exclusivo do orquestrador)
- [x] **M01 —** O usuário autorizou o merge após CI verde; autorização registrada para PR #50 no HEAD `07a5dab63d8717d839421cd91bdc8345078442db`, base `3414e4e123b0f0d705f02fcf41f45f59d3f0c5a1`. CI `47642184537`, Q01 e Q02 verificados; a PR será rechecado no HEAD final após o commit documental.
- [ ] **M02 —** Merge commit confirmado na branch padrão; registrar PR, merge SHA e horário.
- [ ] **M03 —** Validação pós-merge na branch padrão (testes/smoke aplicáveis), resultado e evidência registrados.
- [ ] **M04 —** Sub-issue encerrada, checkbox correspondente na issue principal marcado e card Kanban em Done, com readback.

**Regra:** o implementador não marca M01–M04, não faz merge e não fecha issue. Se o gate não passar, manter card aberto; comunicar bloqueio. Use `Refs #<child>` na PR, sem `Closes/Fixes` automático.

## Fora de escopo
Tickets posteriores, alterações em sistemas externos não autorizadas e qualquer publicação de dados internos.


## Execução e evidências — 2026-12-06

- Implementação candidata agora entra pelos fluxos `PreviewManualImport`/`CommitManualImport` de SC-03/05 com mapa exato de campos e guarda contra ingestão/reprocessamento genérico. SC-04 recebe PDF original somente como evidência hashada e não extraída; upload genérico não-PDF e CSV manual sem vínculo de artefato permanecem bloqueados.
- A primeira execução completa de `go test ./...` detectou que `X-Amz-Signature` era aceito em URL de evidência. Revisões independentes também identificaram chaves de OAuth, sessão, JWT e API brasileira que poderiam ser armazenadas em filtros/metadata. O helper compartilhado bloqueia esses nomes sem rejeitar `amendment_code` ou `external_key`; testes negativos cobrem URLs, metadata e filtros.
- `go vet ./...`, `go build ./...`, `gofmt -l cmd internal` e `git diff --check` passaram. `make docs-check` passou com 13 manifests, 39 datasets candidatos, 117 fixtures sintéticas e 20 testes Python.
- Race não foi executado localmente porque o container usa `CGO_ENABLED=0` e a instalação de toolchain nativa foi bloqueada por 403 nos endpoints APK. Application CI executou o fluxo completo e passou nos jobs `application` e `secrets` no run `47642184537`, HEAD `07a5dab63d8717d839421cd91bdc8345078442db`.
- P12–P18 continuam bloqueados em CONNECT 403 antes de TLS. Endpoints, layouts, licenças, cobertura, exportações oficiais e smoke S01 seguem sem verificação. I02, S01 e o aceite de fonte ficam abertos; fixtures sintéticas não os substituem.
- Q01 e Q02 PASS no código candidato `2f659a88f5d0a0fc52da0e6049253d094da5b83e`; base `3414e4e123b0f0d705f02fcf41f45f59d3f0c5a1`. Application CI `47642184537` PASS em ambos os jobs no HEAD `07a5dab63d8717d839421cd91bdc8345078442db`; esta atualização é somente o recibo. Q03 readback, merge e validação pós-merge seguem pendentes. I02/S01 continuam bloqueados; issue continua aberta.
