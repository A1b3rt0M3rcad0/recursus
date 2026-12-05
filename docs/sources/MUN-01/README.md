# MUN-01 — Portal municipal (candidato)

O manifesto MUN-01 permanece `UNAVAILABLE_IN_ENVIRONMENT`: P19/P20 bloquearam o proxy antes de TLS, sem resposta da origem. Endpoints, exportações, autenticação, filtros, licença, cobertura e cabeçalhos oficiais continuam desconhecidos. O parser `candidate-v1` só aceita a estrutura sintética do manifesto e não habilita coleta automática.

## Importação manual candidata

O CSV precisa trazer `municipality_ibge_code` em todas as linhas, com o código esperado pelo escopo de importação (o piloto documentado é Imbituba, `4207304`). Isso aplica a regra de ingestão do projeto para CSVs e impede misturar municípios; o manifesto não afirma que o portal inclua essa coluna. Um operador pode adicionar o código apenas se a exportação/manual mapping e a seleção do portal forem autorizadas e registradas.

O import exige exercício com quatro dígitos. Chaves usam a data canônica ISO validada e normalizam aliases de fase aceitos (`liquidação`/`liquidacao`) sem alterar os campos originais do CSV. Essas regras descrevem o parser candidato e não confirmam o formato publicado pelo portal.

As despesas preservam exercício, unidade, documento, beneficiário, fase e data de referência. `empenho`, `liquidação`, `pagamento` e `estorno` permanecem fases distintas. `amount_brl` e `reversal_amount_brl` são normalizados como decimais exatos e ficam separados; o adapter não calcula líquido nem inventa referência de estorno. Atribuição permanece `UNATTRIBUTED` até existir identificador explícito e verificado de emenda. O texto `amendment_link_status` é mantido como alegação da fonte e não cria vínculo.

Receitas municipais ficam em contexto local. `adjustment_amount_brl` é preservado separadamente, inclusive com sinal. Uma receita não vira recebimento de transferência nem é somada a uma emenda sem vínculo documentado. A captura (`observed_at`) é independente da data contábil (`event_date`).

Cada import registra o SHA-256 do CSV recebido, URL, data de exportação, filtros e licença conforme observados ou declarados pelo operador. Completude e schema permanecem desconhecidos; fixtures locais são sintéticas e não servem como smoke oficial.
