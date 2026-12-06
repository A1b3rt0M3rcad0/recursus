# Adapter FED-01 — CGU Portal da Transparência

## Estado da fonte

`internal/adapters/cgu` implementa leitura local de CSV, mapeamento candidato dos três datasets FED-01 e cliente de consulta pontual para a origem oficial. Os fixtures em `fixtures/` são sintéticos. Eles não validam o layout publicado pela CGU, a cobertura de 2024–2026, licença, autenticação, quotas ou frequência de atualização.

O manifest continua com `discovery_status: UNAVAILABLE_IN_ENVIRONMENT`, `verified_endpoints: []` e `source_schema_verified: false`. Os probes P02/P03 registrados em `docs/sources/network-probes.json` falharam no túnel HTTPS do ambiente com CONNECT 403 antes de TLS. O estado da origem não foi observado. Não existe credencial FED-01 configurada neste ambiente. Portanto, este adapter não deve ser marcado como verificado nem habilitado para agenda automática; o fallback oficial/manual continua necessário até descoberta autorizada.

## Contrato candidato local

`StreamCSV` exige que o chamador informe explicitamente o dataset e o delimitador. Aceita UTF-8 com BOM e Latin-1 explícito, IDs permanecem texto, valores BRL usam a normalização decimal exata do parser central, e campos de origem ficam disponíveis em `Record.SourceFields` para arquivamento/replay. O arquivo de entrada tem limite de 64 MiB, cada registro de CSV tem limite de 1 MiB e 4.096 colunas; respostas JSON também têm limite total de 64 MiB e limite de 1 MiB por registro. `Record.Fields` contém somente campos normalizados, para evitar publicar colunas extras da origem. `fed01.Importer.ImportCSV` copia o arquivo para um temporário privado limitado e faz o parse em fluxo; só inicia a publicação depois que o arquivo inteiro foi validado.

| Dataset | Grão do registro | Tipo de observação | Chave candidata dos fixtures |
|---|---|---|---|
| `emendas_parlamentares` | exercício + código da emenda | `amendment` | exercício + código (candidata) |
| `favorecidos_emenda` | exercício + emenda + ID do favorecido | `allocation` | exercício + emenda + favorecido (candidata) |
| `documentos_despesa` | emenda + documento de despesa | `document` | emenda + documento (candidata; exercício não altera a chave) |

Datasets são lidos separadamente; não há junção de emenda, favorecido e documento. O código de município candidato do favorecido permanece `beneficiary_municipality_code`; ele nunca é copiado para `municipality_ibge` nem tratado como local de execução. Se o arquivo trouxer `beneficiary_cnpj`, o CNPJ é mantido somente após validação dos dígitos verificadores; sua presença e seu nome continuam candidatos não oficiais. Linhas repetidas são emitidas para o core decidir duplicidade por conteúdo; retificações conservam a mesma chave e valores diferentes para que o core versione a observação. A chave candidata de documento não muda quando o exercício é omitido ou acrescentado; exercício, quando presente, segue como recorte de cobertura.

Cada registro e resumo informa schema e completude como desconhecidos. Contar linhas de um arquivo não comprova cobertura da origem. A API usa o mesmo mapeamento candidato e, por isso, só aceita um objeto ou array com esses campos; o envelope real ainda não foi observado.

## API autorizada

`NewAPIClient` exige credencial e nome do header fornecidos pelo chamador. As requisições HTTPS são fixadas em `api.portaldatransparencia.gov.br`; o endpoint path e filtros precisam vir de descoberta oficial autorizada. Parâmetros de query com nomes de credenciais são rejeitados, redirects são rejeitados, links `Link: rel=next` só são seguidos no mesmo host e destinos `rel=next` conflitantes são rejeitados. Cada página tem limite de bytes e deve conter UTF-8 válido antes do mapeamento. `ImportJSON` coordena extração paginada, arquiva cada corpo bruto pelo callback obrigatório antes do mapeamento e entrega registros normalizados ao callback do chamador. O locator JSON inclui `page_number` e `row_number`, portanto distingue registros mesmo quando páginas compartilham ETag. A URL de proveniência exclui toda a query para evitar persistir filtros que possam conter valores sensíveis; o importador registra em cada cobertura o SHA-256 da query inicial validada em `request_filter_sha256`, sem persistir seus valores. O cliente não inventa endpoint nem paginação por offset/page, não tenta autenticação sozinho e não agenda consultas.

Exemplo de uso depois de confirmar oficialmente caminho e header:

```go
client, err := cgu.NewAPIClient(cgu.APIConfig{
    APIKeyHeader: confirmedHeader,
    APIKey:       authorizedKey,
})
if err != nil {
    return err
}
summary, err := client.ImportJSON(ctx, cgu.DatasetExpenseDocuments, confirmedPath, confirmedFilters,
    cgu.JSONOptions{}, archivePage, stageObservation)
```

`confirmedHeader`, `confirmedPath` e `confirmedFilters` são entradas de configuração; este exemplo não afirma valores oficiais. Não registre a chave nem o corpo da resposta em logs. Arquive cada resposta original com hash, filtros e data antes de publicá-la.

## Evidência local

`go test -race ./internal/adapters/cgu` valida os três datasets sintéticos, CSV/JSON, paginação por Link, limites de arquivo e registro, retificação, BRL exato, IDs com zeros à esquerda, bloqueio de host externo e sanitização de erros. Essas chaves são candidatas para os fixtures e não foram confirmadas com o portal. A validação local não compara registros com a CGU. O smoke real solicitado pela mini-SPEC permanece pendente de egress e credencial autorizados; nenhum registro oficial foi importado nesta execução.

## Publicação no core

`internal/application/fed01.Importer` consome o adapter e publica cada arquivo/página pelo contrato batch `sources.Service.IngestBatch`. Para CSV, faz staging em disco privado, valida o arquivo inteiro em fluxo e grava o blob bruto uma vez; para API, espera todas as páginas e valida os registros antes de publicar, uma chamada por página. O staging limita o total de bytes de uma importação a 64 MiB e o lote a 100.000 registros. Cada observação guarda seu locator e referencia o mesmo blob bruto da página, com SHA-256 e filtros iniciais por hash na cobertura. Uma falha de escrita no banco pode interromper a publicação depois de algumas linhas; reexecutar o mesmo arquivo é idempotente por chave e checksum e permite completar o lote. `SyncHandler` implementa o contrato do worker e usa um `RequestFactory` injetado para receber apenas paths e filtros que a implantação tenha descoberto e autorizado.

O chamador fornece principal, tenant, fonte e dataset já cadastrados. A autorização de `source:sync`, visibilidade do dataset e limites do armazenamento continuam sendo aplicados pelo serviço de fontes. `cmd/worker` registra o handler somente com `FED01_AUTOMATION_ENABLED=true`, confirmação explícita de autorização/schema/licença/cobertura, paths e header de autenticação configurados, fonte marcada `adapter_verified` e datasets públicos na versão `fed01-candidate-v1`. O nome do filtro de exercício é configurado, não inferido. O runtime desta sessão não tem essas confirmações nem credencial; a agenda FED-01 permanece desligada.

O worker usa uma service account `source_operator` com `source:sync` e tenant atribuído pelo job; claims públicas sem tenant usam `FED01_AUTOMATION_TENANT_ID`, que precisa ser UUID válido. Partições `all` não aplicam filtro de exercício; partições anuais aceitam apenas quatro dígitos entre 1800 e 9999. A migração 000012 adiciona um sinal RLS transacional para permitir que somente esse principal publique artefatos/observações públicas; a migração 000013 admite `transport=worker` na auditoria. O papel não permite cadastrar catálogos nem acessar operações de plataforma.

O adapter não mapeia `financial_event` nem cria identidade canônica/mandato de autoria a partir de nomes. Os formatos e IDs correspondentes dependem do schema oficial, que permanece indisponível; não se deve inferir pagamentos, estágio financeiro ou identidade estável usando documentos ou rótulos. O rótulo de autoria e o tipo de emenda permanecem observações de origem, sem alias canônico. A entrada automática continua desligada até discovery, autorização e validação de origem.
