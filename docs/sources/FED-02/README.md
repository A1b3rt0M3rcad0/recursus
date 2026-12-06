# Adapter FED-02 — Transferegov Transferências Especiais

## Estado da fonte

`internal/adapters/transferegov_especiais` implementa mapeamento candidato de cinco datasets JSON e um cliente paginado por `Link: rel=next`. P04/P24 apontam para a documentação oficial e falharam com CONNECT 403 antes de TLS. O schema, endpoints, autenticação, filtros, paginação real, cobertura, licença e frequência permanecem desconhecidos; o manifest segue `UNAVAILABLE_IN_ENVIRONMENT` e `MANUAL_ONLY_PENDING_VERIFICATION`. Nenhum registro oficial foi importado.

O cliente fixa requisições em `api-publica.transferegov.gestao.gov.br`, exige path e filtros iniciais fornecidos pelo chamador, permite headers explicitamente configurados, rejeita query parameters com nomes de credenciais, redirects e cursores fora do host oficial. `ImportJSONPages` segue toda a cadeia same-origin, oferece cada resposta ao arquivador e mantém os observations em staging até todas as páginas passarem pelo parser. O limite padrão é 100 páginas, 64 MiB totais, 16 MiB por página e 100.000 registros; o cliente aceita configuração menor e limita qualquer página a 64 MiB. Ciclos de cursor, falha de fetch/schema, limite excedido ou cancelamento não chamam o publicador. Depois de uma extração completa, `internal/application/fed02.Importer` encaminha cada observation e o payload raw da página ao core. Escritas parciais do core são idempotentes por external key e hash de conteúdo; repetição refaz a cadeia completa. Páginas sem registros normalizados são rejeitadas pelo parser candidato e ainda não têm arquivamento raw-only.

O handler do scheduler fica desativado por padrão. Só é registrado com confirmações explícitas de autorização, schema, licença e cobertura, tenant de serviço, paths/filtro/header configurados, storage raw e um catálogo que marque fonte e dataset como verificados com o mapper correspondente. Um job público sem tenant herda o tenant de serviço configurado; job manual mantém o tenant autorizado da claim. Partições `all` não enviam filtro de exercício; partições anuais usam o parâmetro configurado. A escrita pública por `source_operator` requer o gate do source core definido em R-013. Cada execução parte da requisição inicial e consome toda a cadeia antes de gravar o checkpoint de conclusão. O importador chama `sources.Service.IngestBatch` uma vez por página e as observações dessa página compartilham o mesmo blob bruto. O cursor Link não é tratado como watermark nem checkpoint incremental, pois esse comportamento real não foi observado. Nenhum endpoint, parâmetro de filtro, autenticação ou uso real de `Link` foi verificado.

O locator contém página, linha e SHA-256 do URL de requisição. A URL persistida remove a query; o cursor completo nunca é escrito no log nem no artefato de observation. ETag/Last-Modified e content type são preservados quando presentes; concluir a cadeia de páginas não declara cobertura completa.

## Mapeamento candidato

| Dataset | Tipo de observation | Chave candidata | Valores financeiros preservados separadamente |
|---|---|---|---|
| `emendas_especiais` | `amendment` | exercício + código da emenda | `planned_amount` |
| `planos_acao` | `instrument` | ID do plano de ação | `planned_amount`; código da emenda permanece referência externa |
| `parcelas_repasses` | `transfer` | ID do plano + ID do evento/parcela (candidata) | `transferred_amount` |
| `beneficiarios_especiais` | `allocation` | cursor + página + linha + fingerprint do registro; somente locator de staging | `planned_amount` |
| `execucao_documentos_especiais` | `document` | plano + ID do documento | `document_amount`; não é somado ao repasse |

Todos os IDs permanecem texto para conservar zeros à esquerda. O campo de origem `municipality_ibge_code` é armazenado como `source_municipality_code` até que seu papel seja confirmado; ele não é promovido ao município normalizado do core. O campo explícito `beneficiary_municipality_code` também não é reinterpretado como local de execução. O parser exige os tipos do schema candidato para campos declarados: IDs/textos como string, exercício como inteiro JSON e montantes como número JSON. Os códigos de emenda e plano são referências FED-02; eles não fundem nem somam valores FED-01. O adapter preserva `action_plan_id` e `amendment_external_code` para reconciliação posterior.

Os valores planejados, transferidos e de documento usam campos diferentes e não são agregados. `record_kind` de execução permanece texto de origem: sem contrato oficial, não inferimos fase/evento financeiro. O manifest não contém ID estável de beneficiário; o locator de cursor/página/linha/fingerprint só separa linhas no lote recebido e não deve ser usado para deduplicação entre snapshots. A chave inclui o fingerprint do cursor para não colidir quando páginas iguais usam o mesmo índice local. Referências a emenda e plano são preservadas, mas a detecção persistente de órfãos e o merge de identidade ainda dependem de um consumidor que publique o lote no core.

Os campos no manifest e fixtures continuam `UNVERIFIED_CANDIDATE`; os fixtures são sintéticos. `ReconcileReferences` gera relações candidatas entre planos, FED-01, parcelas, beneficiários e documentos; só classifica vínculos, ambiguidades, referências ausentes ou órfãos quando os dois manifests informam schema verificado e snapshots completos. O resultado contém somente IDs, não valores financeiros. A função não publica nem persiste relatório de conciliação; nenhum valor de FED-01 é unido ou somado a FED-02. A integração técnica worker/core está implementada atrás dos gates, mas agenda automática, filtro e mapper não estão validados pela origem. Smoke de recorte autorizado, reconciliação oficial e aceitação permanecem pendentes.

## Validação local

`go test -race ./internal/adapters/transferegov_especiais ./internal/application/fed02 ./cmd/worker` cobre mapeamento candidato, decimal exato, IDs com zeros, cursor `Link` same-origin, staging da paginação inteira, ciclo e limites, falha de página sem publicação, provenance, deduplicação, gates de worker e classificação conservadora de referências. Isso valida somente os contratos sintéticos locais, não a API Transferegov.
