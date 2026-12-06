# SC-04 — Diário Oficial do Estado

## Estado da fonte

P15 registra bloqueio do proxy antes de TLS; o portal e o servidor de origem não responderam. Edições, páginas, licença, cobertura e comportamento de busca continuam desconhecidos. `candidate-v1` valida apenas metadados candidatos recebidos por canal autorizado.

## Metadados e arquivo PDF

`internal/adapters/doe` preserva ID do ato quando disponível; sem ID, usa URL do documento, edição, página e `pdf_sha256` como chave candidata. `ImportCSV` exige tokens opacos produzidos por `PDFHashBindings` a partir de PDFs já inspecionados e armazenados; confere a URL/edição/página/hash de cada linha. Metadados de PDF fabricados ou um mapa de hashes arbitrário não autorizam a importação. A data da publicação fica em `reference_dates`, separada de `observed_at`, que registra a captura. `value_attribution_status` tem de ser `UNATTRIBUTED`; menção em ato não atribui automaticamente um valor.

`InspectManualPDF` aceita somente um PDF já entregue pelo operador, com URL, edição, página, instante de captura e callback de armazenamento bruto. A API de artefatos `POST /v1/sources/SC-04/datasets/atos_portarias/artifacts` liga esse fluxo ao armazenamento: o campo multipart `metadata` leva `UploadInput`, e `file` deve ser um PDF. Metadados opcionais `act_id`, `act_type`, `instrument_code` e `publication_date` permanecem candidatos; publicação fica em `reference_dates`. A chave do ato usa `act_id` quando presente ou URL/edição/página caso contrário, permitindo registrar revisões do mesmo documento com hashes distintos.

A rota pública de importação manual recusa CSV SC-04 enquanto não puder resolver e verificar os vínculos dos hashes com PDFs armazenados; a rota de artefatos também recusa conteúdo SC-04 que não seja PDF, e o reprocessamento genérico de observações não é permitido. `doe.ImportCSV` continua disponível no pacote do adapter para uso com `PDFHashBindings` verificados, mas não é exposto como importação genérica pela API. URLs de documento e proveniência com parâmetros típicos de credenciais, códigos de autenticação ou assinatura são rejeitadas. A API atual não recebe transcrição. `InspectManualPDF` confirma que o armazenamento recebeu o mesmo tamanho e SHA-256 do arquivo original; o adapter pode preservar texto transcrito manualmente como `MANUAL_TRANSCRIPTION_UNVERIFIED`, sem extrair texto, rodar OCR ou declarar extração validada. Sem texto fornecido, o estado fica `TEXT_UNAVAILABLE`. O pacote não busca documentos no portal nem contorna controles de acesso.
