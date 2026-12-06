# SC-05 — TCE/SC Farol e e-Sfinge

## Estado da fonte

P16–P18 registram bloqueio do proxy antes de TLS. Nenhum endpoint, export, esquema de filtros, licença, cobertura ou atualização foi confirmado. O histórico desde 2015 e a rastreabilidade ampliada de pagamentos desde 2026 são relatos das specs do projeto, não observações deste ambiente.

## Evidência secundária e deduplicação

`internal/adapters/tce_sc` valida os candidatos `painel_emendas_agregadas`, `pagamentos_rastreaveis` e `esfinge_declaracoes`. Todo resultado TCE é marcado como `secondary_evidence`; painel agregado e pagamento rastreável também são candidatos a espelho (`mirror=true`), e o painel exige `aggregation_role=MIRROR`. e-Sfinge exige `is_secondary_evidence=true`, mas uma declaração não é automaticamente classificada como o mesmo pagamento. Nenhum resultado é promovido a transferência canônica nem somado a CGU, SC-01 ou portais municipais.

`FindPotentialPrimaryOverlaps` compara exercício+código candidato de emenda (ou código de instrumento explícito) com chaves primárias fornecidas. A saída sinaliza revisão humana como `REVIEW_POSSIBLE_MIRROR_NO_AUTOMATIC_DEDUP`; ela não remove linhas nem decide que dois fatos são iguais.

As importações candidatas passam pela prévia manual `POST /v1/sources/SC-05/datasets/{datasetID}/imports` (campos multipart `metadata` e `file`) e pela confirmação `POST /v1/manual-imports/{id}/commit`. Exigem URL de origem, instante de exportação, mapa de filtros e mapeamento exato de todos os campos do layout. A prévia mantém `administrative_observation`, inclusive para declarações e-Sfinge, sem promover registros a fatos canônicos. As rotas genéricas de upload de artefato e reprocessamento de observação recusam SC-05 para impedir gravação sem o preflight.

Datas de pagamento permanecem em `reference_dates`, separadas do instante de captura. Fornecedor e município são preservados como campos relatados. A localização tem o papel `reported_municipality_not_execution_site`; sede do fornecedor e município declarado não provam onde ocorreu a execução. Proveniência conserva URL, data da exportação, filtros e licença declarada. Fixtures e testes são sintéticos; não substituem a conferência de três emendas e uma relação real com fornecedor.
