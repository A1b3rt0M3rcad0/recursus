# FED-04 — Transferegov Discricionárias

Este diretório descreve candidatos de integração, não um contrato observado. A documentação e a área de downloads foram citadas no catálogo, mas os probes P06, P26 e P27 falharam no túnel CONNECT do proxy em 2026-12-04 e 2026-12-05, antes de TLS. O servidor de origem não foi observado.

O manifesto mantém separados os candidatos de programas, propostas, metas e instrumentos. `formats/api.json` e `formats/csv.json` registram métodos candidatos em arquivos independentes. Endpoint, arquivo, colunas, filtros, autenticação, paginação, licença, cobertura e schema oficial permanecem desconhecidos. Os fixtures são sintéticos; não habilitam ingestão automática.

O parser `internal/adapters/transferegov_discricionarias` aceita JSON candidato para os datasets de `formats/api.json` e CSV apenas para `instrumentos_discricionarias`, conforme `formats/csv.json`. O parser compartilhado também aceita encoding e delimitador declarados no import manual. Os adapters produzem `administrative_observation` com `candidate_entity_type` e os campos exatos do fixture; não publicam dados canônicos nem fazem requisições de rede. O fingerprint considera nomes normalizados e tipos candidatos, independentemente da ordem das colunas; mudança no conjunto de campos ou nos tipos é rejeitada.

Proposta e instrumento são tipos candidatos separados e datasets distintos. Meta referencia proposta e instrumento referencia proposta apenas quando um ID explícito está no registro; `FindOrphans` reporta referências sem correspondência por ID. `CompareIdentifiers` mede sobreposição de IDs somente quando uma base de equivalência foi verificada; no estado atual, ela retorna `UNKNOWN_UNVERIFIED`. Não se usa nome, valor ou nome de arquivo para inferir relação entre FED-03 e FED-04.

Antes de habilitar o adapter, obter documentação e amostra autorizada, completar cada manifesto de formato com evidência observada, confirmar a chave de cada dataset, preservar IDs como texto, medir entrada/saída/órfãos, validar licença e medir interseção FED-03. O smoke oficial e a publicação no core ainda não foram executados.
