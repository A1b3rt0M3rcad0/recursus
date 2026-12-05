# FED-04 — Transferegov Discricionárias

Este diretório descreve candidatos de integração, não um contrato observado. A documentação e a área de downloads foram citadas no catálogo, mas os probes P06, P26 e P27 falharam no túnel CONNECT do proxy em 2026-12-04 e 2026-12-05, antes de TLS. O servidor de origem não foi observado.

O manifesto mantém separados os candidatos de programas, propostas, metas e instrumentos. APIs e CSV podem coexistir, mas endpoint, arquivo/manifesto CSV, colunas, filtros, autenticação, paginação, licença, cobertura e schema permanecem desconhecidos. Os fixtures são sintéticos; não habilitam ingestão automática.

Os parsers `internal/adapters/transferegov_discricionarias` e `internal/adapters/transferegov_candidates` aceitam JSON candidato ou CSV com encoding e delimitador declarados. Eles produzem `administrative_observation` com `candidate_entity_type` e os campos exatos do fixture; não publicam dados canônicos nem fazem requisições de rede. O fingerprint identifica o conjunto/ordem das colunas observadas; qualquer desvio do contrato local de fixture é rejeitado.

Proposta e instrumento são tipos candidatos separados e datasets distintos. Meta referencia proposta e instrumento referencia proposta apenas quando um ID explícito está no registro; `FindOrphans` reporta referências sem correspondência por ID. `CompareIdentifiers` mede sobreposição de IDs somente quando uma base de equivalência foi verificada; no estado atual, ela retorna `UNKNOWN_UNVERIFIED`. Não se usa nome, valor ou nome de arquivo para inferir relação entre FED-03 e FED-04.

Antes de habilitar o adapter, obter documentação e amostra autorizada, registrar por formato um manifesto independente, confirmar a chave de cada dataset, preservar IDs como texto, medir entrada/saída/órfãos, validar licença e medir interseção FED-03. O smoke oficial e a publicação no core ainda não foram executados.
