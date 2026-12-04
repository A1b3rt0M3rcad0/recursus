# Discovery de fontes federais e IBGE

**Data da verificação de rede:** 2026-12-04. **Escopo:** GEO-01 e FED-01–FED-04, conforme `docs/planning/recursos/specs/03-fontes.md` e issue R-002.

Seis URLs oficiais foram tentadas pelo ambiente Cloud. O proxy bloqueou cada túnel HTTPS com HTTP 403 antes de estabelecer TLS (`curl` exit 56; status HTTP de origem `000`). Portanto, o estado abaixo descreve a conectividade deste ambiente; não indica indisponibilidade do serviço de origem. As respostas dos servidores, os modelos oficiais, as licenças, os parâmetros, a paginação, as quotas, a cobertura e os schemas permanecem desconhecidos. A evidência sanitizada está em `network-probes.json`.

Cada `manifest.json` preserva os links oficiais publicados no plano, registra o teste e deixa endpoints de coleta verificados vazios. Grãos, filtros, chaves e campos são candidatos transcritos do plano ou inventados apenas para testar o envelope local; cada um está marcado como não verificado. Em `candidate_schema`, `required_in_fixture` significa somente que o campo existe nos registros sintéticos de teste; não afirma que a origem o exige. Os fixtures contêm exatamente três exemplos sintéticos por dataset candidato. Não são respostas da fonte, não comprovam campos ou chaves oficiais e não podem ser usados como dados de cobertura.

| Fonte | Estado no ambiente | Fallback registrado |
|---|---|---|
| GEO-01 IBGE | `UNAVAILABLE_IN_ENVIRONMENT` | `MANUAL_ONLY_PENDING_VERIFICATION` |
| FED-01 CGU | `UNAVAILABLE_IN_ENVIRONMENT` | `MANUAL_ONLY_PENDING_VERIFICATION` |
| FED-02 Transferegov Especiais | `UNAVAILABLE_IN_ENVIRONMENT` | `MANUAL_ONLY_PENDING_VERIFICATION` |
| FED-03 Transferegov Parcerias | `UNAVAILABLE_IN_ENVIRONMENT` | `MANUAL_ONLY_PENDING_VERIFICATION` |
| FED-04 Transferegov Discricionárias | `UNAVAILABLE_IN_ENVIRONMENT` | `MANUAL_ONLY_PENDING_VERIFICATION` |

O rascunho da configuração Cloud inclui os hosts oficiais usados por este ticket. O rascunho ainda precisa ser publicado para alterar a política de rede do ambiente atual. Até uma nova leitura autorizada passar, mantenha as fontes como não verificadas; não habilite ingestão automática nem declare G1 concluído.

Depois que os hosts estiverem acessíveis, repetir o smoke de leitura e registrar endpoint efetivo, licença, escopo de autorização, autenticação, parâmetros reais, paginação, quotas, schema fingerprint, amostra anonimizada e hash, cobertura, retificações e comportamento de 401/403/429/5xx. Só então trocar o estado da fonte. Não guardar chaves de API nem dados pessoais nos manifests ou fixtures.

Execute `python3 docs/sources/validate_discovery.py` para validar manifests e fixtures. O checker confirma o schema local do envelope, os tipos candidatos declarados e os três registros sintéticos por dataset; não valida schemas de origem. `make ci` executa esse checker em conjunto com os demais testes.

A sobreposição entre FED-03 e FED-04 permanece `NOT_MEASURED`: endpoints e chaves oficiais não foram observados, então a comparação exige uma leitura autorizada futura. O catálogo também prevê aliases históricos do IBGE e autoria/tipo de emenda; aparecem nos manifests apenas como campos candidatos não verificados.
