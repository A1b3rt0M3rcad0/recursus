# FED-03 — Transferegov Gestão de Parcerias

Este diretório descreve candidatos de integração, não um contrato observado da API. A documentação foi citada no catálogo, mas os probes P05 e P25 falharam no túnel CONNECT do proxy em 2026-12-04 e 2026-12-05, antes de TLS. O servidor de origem não foi observado.

Os cinco datasets no manifesto são candidatos sintéticos: programas, instrumentos, eventos financeiros, planos de trabalho e prestação de contas. `formats/api.json` separa o manifesto candidato da API e lista os datasets previstos. Endpoint, filtros, autenticação, paginação, licenciamento, cobertura e nomes/tipos reais de campos permanecem desconhecidos. A ingestão automática está desabilitada.

O parser `internal/adapters/transferegov_parcerias` aceita JSON candidato para os datasets listados em `formats/api.json`. Nenhum formato CSV está manifestado para FED-03, então `ImportCSV` o rejeita. O parser compartilhado suporta CSV em fontes que declaram esse método. Os adapters produzem `administrative_observation` com `candidate_entity_type` e os campos exatos do fixture; não publicam dados canônicos, não inferem fase/estágio financeiro e não fazem requisições de rede. O fingerprint considera nomes normalizados e tipos candidatos, independentemente da ordem das colunas; mudança no conjunto de campos ou nos tipos é rejeitada.

IDs de programa, instrumento, evento, plano e prestação são texto. Planos e prestação de contas guardam a referência candidata ao instrumento por ID explícito; `FindOrphans` compara apenas esses campos. A proposta permanece distinta do instrumento; `event_type` e `amount_brl` não determinam por si só fase, estágio, município ou vínculo com emenda. Nenhum join por nome, valor, arquivo ou texto livre é tratado como identidade.

Antes de habilitar o adapter, obter documentação e amostra autorizada, completar o manifesto por endpoint/formato, confirmar filtros e cursores, medir páginas/contagens/cobertura, validar a licença e comparar chaves reais com FED-04. O smoke oficial e a publicação de eventos no core ainda não foram executados.
