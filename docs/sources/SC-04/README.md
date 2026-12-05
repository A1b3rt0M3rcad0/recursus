# SC-04 — Diário Oficial do Estado

## Estado da fonte

P15 registra bloqueio do proxy antes de TLS; o portal e o servidor de origem não responderam. Edições, páginas, licença, cobertura e comportamento de busca continuam desconhecidos. `candidate-v1` valida apenas metadados candidatos recebidos por canal autorizado.

## Metadados e arquivo PDF

`internal/adapters/doe` preserva ID do ato quando disponível; sem ID, usa URL do documento, edição, página e `pdf_sha256` como chave candidata. `ImportCSV` exige tokens opacos produzidos por `PDFHashBindings` a partir de PDFs já inspecionados e armazenados; confere a URL/edição/página/hash de cada linha. Metadados de PDF fabricados ou um mapa de hashes arbitrário não autorizam a importação. A data da publicação fica em `reference_dates`, separada de `observed_at`, que registra a captura. `value_attribution_status` tem de ser `UNATTRIBUTED`; menção em ato não atribui automaticamente um valor.

`InspectManualPDF` aceita somente um PDF já entregue pelo operador, com URL, edição, página, instante de captura e callback de armazenamento bruto. Confirma que o armazenamento recebeu o mesmo tamanho e SHA-256 do arquivo original. Se o operador fornecer transcrição revisada manualmente, também a preserva em armazenamento bruto separado e registra seu hash como `MANUAL_TRANSCRIPTION_UNVERIFIED`; não extrai texto, não roda OCR e não declara a extração validada. Sem texto fornecido, o estado fica `TEXT_UNAVAILABLE`. O pacote não busca documentos no portal nem contorna controles de acesso.
