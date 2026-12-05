# Discovery e evidências de fontes

**Datas das tentativas de rede:** 2026-12-04 e 2026-12-05. **Escopo documentado:** GEO-01, FED-01–FED-04 (R-002), SC-01–SC-05 (R-003) e MUN-01–MUN-03 (R-004), conforme `docs/planning/recursos/specs/03-fontes.md`, `04-ingestao.md` e os respectivos issues.

Foram tentadas 32 URLs oficiais: 23 sondagens iniciais em 2026-12-04 (seis federais/IBGE, 12 estaduais/TCE e cinco municipais) e nove rechecagens em 2026-12-05: quatro de documentação/download Transferegov (P24–P27) e cinco endereços estaduais para SC-01/SC-02 (P28–P32). Todas falharam no túnel HTTPS do proxy deste ambiente (`curl` exit 56, mensagem `CONNECT tunnel failed, response 403`, status HTTP da origem `000`, sem IP remoto e sem TLS). Isso descreve somente a saída de rede do workspace; nenhum servidor de origem respondeu. Os comandos, URLs, datas e resultados estão sanitizados em `network-probes.json`. O MUN-03 não foi sondado: sem ID/range autorizado da planilha, uma requisição ao serviço genérico não validaria acesso ao recurso privado.

Os links abaixo vieram do catálogo e das specs do projeto. Eles não foram abertos nesta execução. Por isso os manifests marcam `documentation_accessed_in_this_run: false`, `source_server_status: NOT_OBSERVED`, `verified_endpoints: []`, licença, autenticação, paginação e quotas como desconhecidas, e mantêm ingestão automática desabilitada. Os campos e chaves propostos estão marcados como candidatos não verificados. `required_in_fixture` quer dizer apenas que o campo aparece no fixture sintético local.

| Fonte | Método indicado pelo plano | Cobertura ou limite conhecido | Estado deste ambiente |
|---|---|---|---|
| GEO-01 IBGE | API de localidades | Imbituba é identificada no plano pelo código IBGE 4207304; resposta atual não observada. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| FED-01 CGU | CSV/API | Cobertura do piloto 2024–2026 não verificada. | Parser candidato implementado em R-013; `UNAVAILABLE_IN_ENVIRONMENT`, fallback manual pendente, sem ingestão automática |
| FED-02 Transferegov Especiais | API | Contrato, chaves e paginação da API nova não verificados. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| FED-03 Transferegov Parcerias | API | Relação com programa/instrumento e eventual vínculo a emenda não verificados. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| FED-04 Transferegov Discricionárias | API/CSV | Chaves para medir sobreposição com FED-03 não observadas. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual pendente |
| SC-01 SC Transferências / CGE | CSV oficial anunciado; importação manual se necessário | A spec relata publicação de CSVs 2012–2023 em 2023. Atualização após 2023 e inclusão de emendas/convênios simplificados não foram verificadas. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback `MANUAL_ONLY_PENDING_VERIFICATION` |
| SC-02 Transparência estadual / SEF-SIGEF | Consulta/exportação pública a identificar | Export/API, chaves de empenho/liquidação/pagamento e vínculo com emendas não verificados. Não presumir que integração interna seja pública. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual |
| SC-03 ALESC Portal de Emendas | Exportação pública ou acesso institucional autorizado | Exercícios, planos e status não verificados. O plano informa que a área municipal pode requerer conta; não se presumem requisitos observados. | `UNAVAILABLE_IN_ENVIRONMENT`; fallback manual, sem credenciais de terceiros |
| SC-04 Diário Oficial estadual | Pesquisa documental manual | Edições, cobertura e busca por identificadores não verificadas. Valor não será atribuído automaticamente a partir de menção ambígua. | `UNAVAILABLE_IN_ENVIRONMENT`; arquivamento manual com URL, edição, página e hash |
| SC-05 TCE/SC Farol e e-Sfinge | Exportação oficial/manual | A spec relata histórico do painel desde 2015 e rastreabilidade ampliada de pagamentos desde 2026; período, atualização e exportação não foram verificados. e-Sfinge é evidência secundária. | `UNAVAILABLE_IN_ENVIRONMENT`; automação não comprovada |
| MUN-01 IPM Atende.Net | CSV/XLSX oficial se disponível; manual autorizado | Formato, filtros, endpoints e campos não verificados; vínculo a emenda só por chave explícita. | `UNAVAILABLE_IN_ENVIRONMENT`; P19–P20 bloqueadas antes de TLS |
| MUN-02 Diário/LOA/Emendas | Documento oficial/manual | A pesquisa do projeto não localizou download integral de emendas 2026; cobertura atual não verificada. | `UNAVAILABLE_IN_ENVIRONMENT`; P21–P23 bloqueadas antes de TLS |
| MUN-03 Planilha Convênios | Leitura somente leitura após autorização; exportação manual | Seis abas conforme spec, sem reobservação; ID/range e binding de credencial ausentes neste workspace. | Não sondada sem recurso autorizado; importação automática desabilitada |

### Adapter GEO-01 implementado em R-005

`internal/adapters/ibge.DecodeMunicipalities` converte o formato candidato `id`/`nome`/UF aninhada em municípios identificados pelo código IBGE; `internal/domain/geography` e a migration 000002 armazenam aliases sem torná-los chaves. A fixture do adapter é sintética, incluindo 4207304 conforme o plano e dois municípios homônimos artificiais. O probe P01 falhou no túnel do proxy antes de TLS; portanto, formato, aliases e correspondência do código com uma resposta atual do IBGE não foram verificados, e este adapter ainda não está validado para ingestão de origem.

### Adapter FED-01 implementado em R-013

`internal/adapters/cgu` mapeia os três datasets sintéticos por CSV e por páginas JSON, com chaves candidatas para emenda/favorecido/documento, BRL decimal exato, campos de linha disponíveis para arquivamento/replay, retificações sem deduplicação no adapter e paginação Link no mesmo host oficial. Os campos do beneficiário não são inferidos como território de execução. O detalhe do contrato e as limitações estão em [`FED-01/README.md`](FED-01/README.md). Endpoints, autenticação, envelope JSON, paginação efetiva e schema oficial seguem desconhecidos; P02/P03 não chegaram a TLS e a integração automática permanece desligada. Os testes locais usam apenas os fixtures sintéticos de três registros por dataset.

## Uso de fontes estaduais e espelhos

SC-01 descreve dados-alvo de proposta, instrumento, portaria, beneficiário, repasse, despesa e prestação de contas. Preservar o código do instrumento como texto. A lacuna pós-2023 não prova ausência de transferências. SC-02 separa empenho, liquidação e pagamento como eventos; cada fase não deve ser somada como se fosse um fluxo independente. SC-03 separa indicação de emenda e plano de trabalho de repasse/pagamento. SC-04 guarda referência documental e trilha de retificações; OCR só entra se necessário e com conferência humana.

SC-05 pode agregar fontes federais, estaduais e municipais. Não some valores do Farol/e-Sfinge junto de CGU, SC Transferências ou do portal municipal sem chaves e deduplicação demonstradas. Declarações e-Sfinge são evidência secundária, não nova transferência. A sede de organização ou fornecedor não comprova onde ocorreu a execução. A sobreposição e a cobertura permanecem `NOT_MEASURED`/não verificadas.

## Fallback de importação

Enquanto o acesso não for validado, usar apenas exportações ou documentos obtidos por canal oficial e autorizado. Para cada arquivo/consulta manual, conservar o artefato original, URL oficial, data/hora, filtros e período, formato/dicionário, licença/termos, hash, contagem importada e erros de leitura. Para o DOE, conservar também edição e página. Para o Farol, conservar origem, esfera, município, exercício e definição da tabela exportada. Não adivinhar endpoints, contornar login/captcha, reutilizar credenciais de terceiros ou habilitar ingestão automática.

Cada dataset tem exatamente três linhas sintéticas para validar localmente o formato candidato e a ida e volta CSV usada pelo teste de contrato. Elas não são amostras oficiais e não permitem comparar com o portal nem demonstrar cobertura. Como os serviços não responderam, a comparação real de três registros e a exportação/importação de origem continuam pendentes de acesso oficial autorizado; o smoke de Imbituba registra essa indisponibilidade, sem declarar integração validada.

## Fontes municipais e planilha de Convênios

**MUN-01 — IPM Atende.Net:** o plano lista menus de receitas, despesas, convênios, contratos e emendas e sugere CSV/XLSX quando disponível. Duas URLs oficiais foram tentadas (P19–P20), sem resposta da origem. Nenhum endpoint, formato, filtro, granularidade ou campo de vínculo a emenda foi confirmado. Até consulta oficial autorizada, não atribuir despesas a emendas por inferência; manter empenho, liquidação, pagamento e estorno como eventos distintos.

**MUN-02 — Diário Oficial/LOA/Emendas:** as três referências públicas do plano foram tentadas (P21–P23), sem resposta da origem. A spec original relata que não havia sido localizado download integral estruturado de emendas 2026; essa cobertura continua não verificada. Coletar manualmente documentos oficiais com exercício, lei, edição, página, URL e hash; separar proposta, previsão na LOA, aprovação, alteração e execução. Preservar atos antigos ao registrar retificação ou remanejamento.

**MUN-03 — Setor de Convênios:** o `04-ingestao.md` descreve seis abas e as respectivas posições de cabeçalho/coluna, mas isso não foi reobservado neste run. O mapeamento está marcado `PROJECT_SPEC_REPORTED_NOT_REOBSERVED`. A spec informa cabeçalho na linha 2 das duas abas de vereadores (pular linha 1); as demais usam linha 1, sujeitas a confirmação. Colunas bancárias reportadas (M nas abas de convênio estadual/portaria pendente, G em UNIÃO e N nas abas de vereadores) ficam excluídas. A coluna K “conta função” de EMENDAS ESTADUAIS fica bloqueada até classificar; memorandos, setores, observações, movimentos internos e texto de relatório passam por classificação e redaction. Não usar posição da linha/aba como ID estável; não inferir valor pago a partir de datas, nem inventar ID de instrumento ainda não publicado.

Não havia ID/range autorizado da planilha nem binding de credencial read-only configurado nesta execução; nenhum acesso à planilha foi tentado. O ID, GID, range, OAuth/service account e linhas reais não entram no repositório. Usar apenas acesso por tenant com autorização read-only ou exportação manual autorizada, manter snapshot consistente e hash em armazenamento privado, e nunca modificar a planilha. Os fixtures MUN são sintéticos e não reproduzem linhas nem valores reais.

O rascunho de configuração Cloud inclui os domínios oficiais citados por R-002–R-004, inclusive `docs.google.com`; ele foi salvo para revisão, mas ainda requer publicação e não altera a política de rede ativa. Para MUN-03, publicação não substitui ID/range e autorização read-only. Até uma leitura autorizada ter êxito, mantenha as fontes como não verificadas.

Execute `python3 docs/sources/validate_discovery.py` para validar manifests, referências de probes e fixtures. `make ci` executa esse checker e os testes Python de envelope, redaction e round-trip sintético, além dos demais checks do projeto. Isso valida somente o contrato local, não schemas, licença, autorização, cobertura ou dados de origem.

Em 2026-12-05, os probes P25–P27 repetiram a documentação FED-03 e a documentação/download FED-04; o proxy voltou a responder 403 ao túnel CONNECT antes de TLS, sem observar o servidor Transferegov.
