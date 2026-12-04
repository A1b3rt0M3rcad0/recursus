# R-007 — Registro de fontes, raw storage e manifests

**Dependências:** R-005  
**Specs:** specs/03-*, specs/04-*  
**Fase:** MVP

## Controle de execução
**Issue principal:** {PARENT} · **GitHub:** {SELF} · **Onda topológica:** 3 · **Prioridade:** P0 — MVP

A issue publicada deve conter dependências GitHub reais e referência às specs/contratos versionados. O agente atualiza este checklist somente mediante evidência. Consultar `execution/01-protocolo.md` e `execution/03-pr-e-evidencias.md`.

## Objetivo
Registro de fontes, raw storage e manifests. Implementar apenas a capacidade deste ticket, reutilizando contratos já aprovados.

## Escopo e entregáveis
Implementar DataSource/Dataset/RawArtifact/Observation; storage privado com checksum, versão e metadados; catálogo.

## Implementação
- [x] **I01 — Preparação:** base `master`=`a92a97f5e63fac6eb4cddbf025c0ff663c7b48a2`; dependências #7 (R-005) e #8 (R-006) fechadas/mergeadas; branch `feat/R-007-source-storage-manifests`, worktree `/workspace/recursos-wt-R-007`; specs 03/04 e contratos de fontes, observações e schema verificados. Project v2 sem permissão para atualizar o card.
- [x] **I02 —** Catálogo REST e Postgres de DataSource/Dataset; DatasetManifest tipado com adapter/schema versions, auth_ref, coverage, pagination, cadence, keys, source_timezone, license e visibility. Contrato em `contracts/dataset-manifest.schema.json`. RawArtifact e Observation persistidos; blob privado endereçado por SHA-256.
- [x] **I03 —** Observação preserva schema/mapping versions, metadados, cobertura, locator e origem recuperável. RLS separa tenants privados; publicação pública exige platform_admin e não associa tenant arbitrário.
- [x] **I04 —** `POST /v1/artifacts/{id}/observations` lê o raw armazenado após verificação integral do checksum e deriva campos de `column_map`; mapping repetido é idempotente e mapping novo acrescenta versão. Nesta issue, reprocessamento aceita CSV com cabeçalho e uma única linha; formatos sem parser ou múltiplas linhas recebem HTTP 422 e seguem para ticket posterior. Limite configurável, paths por hash, nomes fornecidos pelo cliente ignorados, URL/metadata validados. A classificação do upload é streaming em staging privado; ingestão e reprocessamento compartilham quatro slots com espera máxima de 10 segundos, requisições têm limite total de leitura de 15 minutos e ambos os leitores CSV limitam cada registro a 1 MiB e 4096 colunas, inclusive CSVs sem campo municipal. Conteúdo rejeitado não é promovido ao storage.

**Fronteira indicativa de escrita:** source, storage, observations, migrations/source. Confirmar caminhos reais no código e reservar locks antes de despachar. Se precisar tocar arquivo compartilhado, coordenar com o orquestrador.

- Confirmar baseline, dependências, contratos e os dados de entrada/saída na spec.
- Implementar em módulo/adapter apropriado, sem lógica de domínio duplicada nos transports.
- Documentar decisões, erros, autorização, cobertura e limitações pertinentes; versionar migrations/fixtures/contratos quando afetados.
- Não incluir informações operacionais privadas nem credenciais no repositório.

## Testes específicos
- [x] **T01 —** `make ci` PASS: gofmt, `go vet`, `go test -race`, web lint/test/build, `npm audit` (0 vulnerabilidades), 16 testes documentais e upgrade PostgreSQL v1→v4 com assertions do manifesto.
- [x] **T02 —** `make ci` PASS: Go vet e testes com race, lint/test/build web, `npm audit` sem vulnerabilidades, 16 testes documentais e upgrade PostgreSQL v1→v4 com assertions. `make smoke` PASS: catálogo e import sintéticos, município derivado de todas as linhas CSV, metadata divergente e CSV multi-município rejeitados HTTP 400, SHA-256/download exatos, reprocessamento deriva `name` do CSV raw, duplicata HTTP 200, CSV multi-linha homogêneo retorna 422 no reprocessamento, upload excedente HTTP 413, tenant autorizado 200 e tenant cruzado 404 sem conteúdo. Testes cobrem registros CSV limitados a 1 MiB (classificados e sem município), reprocessamento, CSV multilinha válido, cancelamento de ingest/reprocess, capacidade/retirada dos quatro slots, timeouts de fila da rota e serviço com 503 auditado, timeout de leitura do servidor e staging rejeitado sem blob persistido.
- [x] **Verificação adicional —** resposta HTTP rejeita cookies/credenciais; `source:sync` é validado antes de ler multipart; ingestão verifica os municípios do raw CSV e não confia em metadata; classificação usa staging temporário privado com concorrência limitada; leitores de ingestão e reprocessamento limitam registros/colunas CSV; filas de slots da rota e serviço expiram em 10 segundos e registram 503 `artifact_capacity`; o servidor limita a leitura total da requisição a 15 minutos; RLS filtra raw/observações e barra escrita fora do claim; `platform_admin` de conta de serviço não contorna policy de leitura; eventos de mutação são gravados na transação de dados. Auditoria sintética de escrita/reprocessamento/leitura/negação: `3|1|2|2`.

Hash, acesso privado, versionamento, path traversal e payload excessivo.

## Smoke e evidência
- [x] **S01 —** `make smoke` PASS no HEAD de trabalho: health/ready e catálogo de fontes/manifests; import sintético HTTP 201; município verificado nas linhas raw; metadata divergente e CSV multi-município rejeitados HTTP 400; SHA-256 e download exatos; reprocessamento do raw para mapping v2 sem upload novo e com campos derivados; duplicata HTTP 200, reprocessamento de CSV homogêneo multi-linha HTTP 422, excesso HTTP 413, tenant autorizado 200, tenant cruzado 404; auditoria `artifact.write`/`observation.reprocess`/leitura/negação = `3|1|2|2`. Build usou secret BuildKit temporário para CA do proxy; nenhum segredo entrou no repo.

Importar artefato sintético, localizar origem e hash.
Anexar comandos, resultados e evidências sanitizadas à PR. Smoke real somente autorizado; se indisponível, registrar bloqueio e não declarar integração validada.

## Critérios de aceite
- [x] Cada observação possui origem recuperável e visibilidade.
- [x] Testes específicos executados e evidenciados, sem regressões.
- [x] Lint/build/CI aprovados; documentação e contratos atualizados.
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
