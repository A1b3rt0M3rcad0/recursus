# MUN-02 — LOA, emendas e atos municipais (candidato)

O manifesto MUN-02 permanece `UNAVAILABLE_IN_ENVIRONMENT`: P21–P23 bloquearam o proxy antes de TLS, sem resposta da origem. Layouts, cobertura, endpoints, licença e disponibilidade de documentos não foram verificados. `candidate-v1` implementa apenas a estrutura das fixtures sintéticas e não habilita scraping nem coleta automática.

## Emendas e alterações

Importações exigem `municipality_ibge_code` explícito e consistente por linha, além de exercício e documento legal. O status da coluna `documented_status` é uma alegação textual ligada ao documento: `PROPOSED`, `DOCUMENTED_AS_PLANNED`, `DOCUMENTED_AS_APPROVED` e `DOCUMENTED_AS_CHANGED` são candidatos interpretados, não status atuais confirmados. Atos preservam `previous_status`, `new_status`, tipo, data de publicação, edição e página como histórico; uma retificação não substitui nem apaga o registro anterior. Previsão/aprovação na LOA não prova empenho, recebimento ou execução local.

`document_hash` no CSV é mantido como `UNVERIFIED_SOURCE_HASH_CLAIM`; não é checksum do PDF. Para evidência de PDF recebido manualmente por canal autorizado, `loa.InspectManualPDF` limita o tamanho, confere assinatura PDF, persiste os bytes e valida SHA-256/tamanho retornados pelo storage. A evidência registra URL, município, exercício, lei, edição, página e instante de captura. Nenhuma extração/OCR é executada: `TEXT_UNAVAILABLE` continua explícito. A chave do storage é acessada por `OriginalPDFArtifactKey()`.

Proveniência registra SHA-256 do CSV recebido, URL da fonte, data da exportação, filtros e licença informada. Data de publicação não substitui `observed_at`. Schemas e completude continuam desconhecidos até conferência de fonte autorizada; fixtures são sintéticas e não atendem ao smoke real.
