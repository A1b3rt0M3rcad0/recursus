# SC-03 — Portal de Emendas ALESC

## Estado da fonte

P12–P14 registram falha do proxy no CONNECT antes de TLS; nenhum servidor oficial respondeu. Não foram observados exports, autenticação, licença, cobertura por exercício, filtros nem schemas oficiais. Os campos `candidate-v1` abaixo são um contrato local para arquivo manual obtido por canal oficial autorizado.

## Importação candidata

`internal/adapters/alesc` valida os datasets `emendas_alesc` e `planos_trabalho`. O parser exige UTF-8, cabeçalho compatível, data/hora de captura, URL de origem, data da exportação e mapa de filtros (inclusive um mapa vazio quando não houve filtro). Valores e códigos originais ficam em `source_fields`; valores monetários recebem normalização decimal exata separada.

- `emendas_alesc` conserva exercício+código, autor, grupo, destinatário e município do destinatário. A localização é identificada como `recipient_location_candidate`, sem presumir que corresponda ao local de execução.
- `planos_trabalho` usa o código do plano e conserva `amendment_code` como relação candidata explícita. Um plano descreve objeto/status e não comprova empenho, repasse ou pagamento.

O importador está ligado ao fluxo de prévia manual `POST /v1/sources/SC-03/datasets/{datasetID}/imports` (campos multipart `metadata` e `file`) e à confirmação `POST /v1/manual-imports/{id}/commit`. A prévia exige `state_candidate` com URL de origem, instante de exportação e mapa de filtros; o mapeamento deve cobrir exatamente todos os campos do layout. O tipo de entidade é sempre `administrative_observation`. As rotas genéricas de upload de artefato e reprocessamento de observação recusam SC-03 para impedir gravação sem esse preflight.

O resultado sempre tem `source_schema_verified=false` e `completeness=unknown`. O pacote não acessa a ALESC, não grava fatos canônicos e não demonstra os três registros do smoke real. Não carregar fixtures sintéticas como se fossem resposta da origem.
