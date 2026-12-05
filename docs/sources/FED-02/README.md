# Adapter FED-02 — Transferegov Transferências Especiais

## Estado da fonte

`internal/adapters/transferegov_especiais` implementa mapeamento candidato de cinco datasets JSON e um cliente paginado por `Link: rel=next`. P04/P24 apontam para a documentação oficial e falharam com CONNECT 403 antes de TLS. O schema, endpoints, autenticação, filtros, paginação real, cobertura, licença e frequência permanecem desconhecidos; o manifest segue `UNAVAILABLE_IN_ENVIRONMENT` e `MANUAL_ONLY_PENDING_VERIFICATION`.

O cliente fixa requisições em `api-publica.transferegov.gestao.gov.br`, exige path e filtros iniciais fornecidos pelo chamador, permite headers explicitamente configurados, rejeita query parameters com nomes de credenciais, redirects e cursores fora do host oficial. `FetchPage` busca uma página por chamada e devolve `NextCursor` para persistência no checkpoint do scheduler. `ImportJSONPage` arquiva o corpo original antes de mapear records; o consumidor deve publicar raw e observations numa transação por página e descartar o stage se o método falhar. Nenhum endpoint, parâmetro de filtro, autenticação ou uso real de `Link` foi verificado.

O locator contém página, linha e SHA-256 do URL de requisição. A URL persistida remove a query; o cursor completo fica somente no checkpoint interno e nunca é escrito no log pelo adapter. ETag/Last-Modified são preservados quando presentes; a consulta não declara completude a partir da contagem de páginas.

## Mapeamento candidato

| Dataset | Tipo de observation | Chave candidata | Valores financeiros preservados separadamente |
|---|---|---|---|
| `emendas_especiais` | `amendment` | exercício + código da emenda | `planned_amount` |
| `planos_acao` | `instrument` | ID do plano de ação | `planned_amount`; código da emenda permanece referência externa |
| `parcelas_repasses` | `transfer` | ID do plano + ID do evento/parcela (candidata) | `transferred_amount` |
| `beneficiarios_especiais` | `allocation` | cursor + página + linha + fingerprint do registro; somente locator de staging | `planned_amount` |
| `execucao_documentos_especiais` | `document` | plano + ID do documento | `document_amount`; não é somado ao repasse |

Todos os IDs permanecem texto para conservar zeros à esquerda. O código de município segue sob o nome de origem `municipality_ibge_code` até que seu papel seja confirmado. O campo explícito `beneficiary_municipality_code` não é reinterpretado como local de execução. Os códigos de emenda e plano são referências FED-02; eles não fundem nem somam valores FED-01. O adapter preserva `action_plan_id` e `amendment_external_code` para reconciliação posterior.

Os valores planejados, transferidos e de documento usam campos diferentes e não são agregados. `record_kind` de execução permanece texto de origem: sem contrato oficial, não inferimos fase/evento financeiro. O manifest não contém ID estável de beneficiário; o locator de cursor/página/linha/fingerprint só separa linhas no lote recebido e não deve ser usado para deduplicação entre snapshots. A chave inclui o fingerprint do cursor para não colidir quando páginas iguais usam o mesmo índice local. Referências a emenda e plano são preservadas, mas a detecção persistente de órfãos e o merge de identidade ainda dependem de um consumidor que publique o lote no core.

Os campos no manifest e fixtures continuam `UNVERIFIED_CANDIDATE`; os fixtures são sintéticos. O cliente e o parser não habilitam agenda automática nem validam a cadeia emenda → plano → repasse contra o portal. A integração de worker/core, o smoke de recorte autorizado e a conferência com a origem permanecem pendentes.

## Validação local

`go test -race ./internal/adapters/transferegov_especiais` cobre mapeamento dos cinco contratos candidatos, decimal exato, IDs com zeros, cursor `Link` same-origin, retomada por cursor, locator page-aware, query de credencial, cursor cross-origin e ordem archive-before-map. Isso valida somente os contratos sintéticos locais, não a API Transferegov.
