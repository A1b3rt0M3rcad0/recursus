# SC-02 — Transparência estadual / SEF-SIGEF

## Estado de descoberta

O Portal da Transparência estadual e o site da SEF foram rechecados como P31–P32 em 2026-12-05. O proxy negou o túnel CONNECT antes de TLS (curl 56, HTTP de origem 000); nenhum servidor de origem respondeu. P10–P11 registram as tentativas de 2026-12-04. Nenhuma API, exportação, autenticação, licença, chave de empenho/liquidação/pagamento, cobertura 2024–2026 ou relacionamento com SC-01 foi observado. Não presumir que SIGEF/ALESC ou endpoints internos sejam públicos.

`candidate-v1` é uma versão de mapping local, não schema do SEF. `internal/adapters/sef` valida exports CSV candidatos e nunca grava diretamente eventos financeiros canônicos. O arquivo, o exercício, o layout, o separador decimal/milhar e os layouts de data precisam ser declarados na pré-validação.

## Semântica candidata

- `emendas_estaduais` preserva código da emenda, exercício, fonte e favorecido como campos candidatos. Um vínculo com SC-01 só existe quando o mesmo ID oficial for demonstrado.
- `execucao_orcamentaria` preserva empenho, liquidação e pagamento como linhas distintas. O parser normaliza a fase para `empenho`, `liquidacao` ou `pagamento` e inclui a fase na chave para impedir colisão entre estados do mesmo documento. O valor da fase não é somado com as outras fases.
- Valores permanecem decimais exatos; IDs são strings. Uma fase fora do vocabulário candidato é rejeitada para revisão manual, sem conversão silenciosa.

## Fallback manual auditável

Use apenas exportação pública oficial ou arquivo obtido com autorização institucional. O fluxo manual existente em `POST /v1/sources/{source_id}/datasets/{dataset_id}/imports` conserva o arquivo original, hash, URL/versão, metadados de cobertura, mapeamento, contagens e quarentena. O dataset precisa estar registrado antes do preview; não registre como público nem faça commit sem a autorização, licença e visibilidade apropriadas.

Envie `state_candidate` no preview manual; a API chama `sef.ImportCSV` antes do parser genérico e grava as opções, contagem e fingerprint em `metadata.state_candidate_preflight`. Selecione explicitamente `candidate-v1`, exercício, separador, encoding e layouts de data. Para uma fotografia de consulta sem data por linha, use `state_candidate.observed_at` como hora de captura do arquivo; a API usa esse instante como `parser.observed_at` quando não há coluna de data e mantém event_date, quando presente, como data do evento. Preserve os filtros em `metadata`, `coverage` ou `source_version`. Mantenha empenho, liquidação, pagamento, repasse e valor total do instrumento em conjuntos separados; não some fases.

O fallback aceita apenas uma importação manual auditável; não habilita polling automático. Fixtures locais são sintéticas e não validam chave, cobertura ou sobreposição de fontes.
