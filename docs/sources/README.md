# Discovery e evidências de fontes

**Data das tentativas de rede:** 2026-12-04. **Escopo documentado:** GEO-01, FED-01–FED-04 (R-002) e SC-01–SC-05 (R-003), conforme `docs/planning/recursos/specs/03-fontes.md` e os respectivos issues.

Foram tentadas 18 URLs oficiais entre os dois tickets: seis federais/IBGE e 12 estaduais/TCE. Todas falharam no túnel HTTPS do proxy deste ambiente (`curl` exit 56, mensagem `CONNECT tunnel failed, response 403`, status HTTP da origem `000`, sem IP remoto e sem TLS). Isso descreve somente a saída de rede do workspace; nenhum servidor de origem respondeu. Os comandos, URLs, datas e resultados estão sanitizados em `network-probes.json`.

Os links abaixo vieram do catálogo e das specs do projeto. Eles não foram abertos nesta execução. Por isso os manifests marcam `documentation_accessed_in_this_run: false`, `source_server_status: NOT_OBSERVED`, `verified_endpoints: []`, licença, autenticação, paginação e quotas como desconhecidas, e mantêm ingestão automática desabilitada. Os campos e chaves propostos estão marcados como candidatos não verificados. `required_in_fixture` quer dizer apenas que o campo aparece no fixture sintético local.

| Fonte | Método indicado pelo plano | Cobertura ou limite conhecido | Estado deste ambiente |
|---|---|---|---|
| GEO-01 IBGE | API de localidades | Imbituba é identificada no plano pelo código IBGE 4207304; resposta atual não observada. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| FED-01 CGU | CSV/API | Cobertura do piloto 2024–2026 não verificada. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| FED-02 Transferegov Especiais | API | Contrato, chaves e paginação da API nova não verificados. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| FED-03 Transferegov Parcerias | API | Relação com programa/instrumento e eventual vínculo a emenda não verificados. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| FED-04 Transferegov Discricionárias | API/CSV | Chaves para medir sobreposição com FED-03 não observadas. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| SC-01 SC Transferências / CGE | CSV oficial anunciado; importação manual se necessário | A spec relata publicação de CSVs 2012–2023 em 2023. Atualização após 2023 e inclusão de emendas/convênios simplificados não foram verificadas. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback `MANUAL_ONLY_PENDING_VERIFICATION` |
| SC-02 Transparência estadual / SEF-SIGEF | Consulta/exportação pública a identificar | Export/API, chaves de empenho/liquidação/pagamento e vínculo com emendas não verificados. Não presumir que integração interna seja pública. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual |
| SC-03 ALESC Portal de Emendas | Exportação pública ou acesso institucional autorizado | Exercícios, planos e status não verificados. O plano informa que a área municipal pode requerer conta; não se presumem requisitos observados. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual, sem credenciais de terceiros |
| SC-04 Diário Oficial estadual | Pesquisa documental manual | Edições, cobertura e busca por identificadores não verificadas. Valor não será atribuído automaticamente a partir de menção ambígua. | `UNAVAILABLE_IN_ENVIRONMENT`; arquivamento manual com URL, edição, página e hash |
| SC-05 TCE/SC Farol e e-Sfinge | Exportação oficial/manual | A spec relata histórico do painel desde 2015 e rastreabilidade ampliada de pagamentos desde 2026; período, atualização e exportação não foram verificados. e-Sfinge é evidência secundária. | `UNAVAILABLE_IN_ENVIRONMENT`; automação não comprovada |

## Uso de fontes estaduais e espelhos

SC-01 descreve dados-alvo de proposta, instrumento, portaria, beneficiário, repasse, despesa e prestação de contas. Preservar o código do instrumento como texto. A lacuna pós-2023 não prova ausência de transferências. SC-02 separa empenho, liquidação e pagamento como eventos; cada fase não deve ser somada como se fosse um fluxo independente. SC-03 separa indicação de emenda e plano de trabalho de repasse/pagamento. SC-04 guarda referência documental e trilha de retificações; OCR só entra se necessário e com conferência humana.

SC-05 pode agregar fontes federais, estaduais e municipais. Não some valores do Farol/e-Sfinge junto de CGU, SC Transferências ou do portal municipal sem chaves e deduplicação demonstradas. Declarações e-Sfinge são evidência secundária, não nova transferência. A sede de organização ou fornecedor não comprova onde ocorreu a execução. A sobreposição e a cobertura permanecem `NOT_MEASURED`/não verificadas.

## Fallback de importação

Enquanto o acesso não for validado, usar apenas exportações ou documentos obtidos por canal oficial e autorizado. Para cada arquivo/consulta manual, conservar o artefato original, URL oficial, data/hora, filtros e período, formato/dicionário, licença/termos, hash, contagem importada e erros de leitura. Para o DOE, conservar também edição e página. Para o Farol, conservar origem, esfera, município, exercício e definição da tabela exportada. Não adivinhar endpoints, contornar login/captcha, reutilizar credenciais de terceiros ou habilitar ingestão automática.

Cada dataset tem exatamente três linhas sintéticas para validar localmente o formato candidato e a ida e volta CSV usada pelo teste de contrato. Elas não são amostras oficiais e não permitem comparar com o portal nem demonstrar cobertura. Como os serviços não responderam, a comparação real de três registros e a exportação/importação de origem continuam pendentes de acesso oficial autorizado; o smoke de Imbituba registra essa indisponibilidade, sem declarar integração validada.

O rascunho de configuração Cloud inclui os domínios oficiais citados por R-002/R-003. Ele ainda requer publicação para mudar a política de rede do ambiente. Até que uma nova leitura autorizada tenha êxito, mantenha os estados das fontes como não verificados.

Execute `python3 docs/sources/validate_discovery.py` para validar os manifests e fixtures. `make ci` executa esse checker e os testes Python de envelope e round-trip sintético, além dos demais checks do projeto. Isso valida somente o contrato local, não schemas, licença, cobertura ou dados de origem.
