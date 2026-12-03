# 03 — Catálogo de fontes e descoberta técnica
Data de pesquisa: 03/12/2026. Status: D = documentação/método oficial localizado; P = portal/funcionalidade localizada, contrato de coleta pendente; I = acesso interno ou condicionado. Nenhum status significa adapter executado. Catálogo estruturado em `contracts/fontes.json`.

## Federação: chaves de referência
**IBGE (GEO-01, D)** — https://servicodados.ibge.gov.br/api/docs/localidades ; https://servicodados.ibge.gov.br/api/v1/localidades/municipios ; https://www.ibge.gov.br/cidades-e-estados/sc/imbituba.html. Importar UF/município por códigos estáveis, nome e aliases históricos; Imbituba=4207304. Cache mensal; jamais usar nome sozinho como identidade.

## Federal
**FED-01 — CGU, Portal da Transparência (D)**
- https://portaldatransparencia.gov.br/download-de-dados/ ; https://api.portaldatransparencia.gov.br/swagger-ui/index.html
- Datasets: emendas parlamentares, emendas por favorecido, emendas por documentos de despesa; obter dicionário, periodicidade e arquivos efetivamente publicados. Preferir CSV para histórico, API para consulta pontual (credencial/rate limit a verificar). Swagger divulga GET de documentos por código de emenda; conferir contrato e autorização antes de uso.
- Grão: emenda no exercício e autoria, favorecido/destinação e documento de despesa; separar autor, tipo, código, exercício, valores e documentos. Filtrar por beneficiário/município com código disponível e CNPJ validado; nunca presumir que localização do favorecido é local da obra.
- Partição: dataset + exercício/mês conforme fonte. Atualização proposta diária; recarga períodos recentes para retificações. Aceite: reproduzir um recorte de Imbituba com amostra comparada ao portal e provar que documentos não multiplicam valor da emenda.

**FED-02 — Transferegov, Transferências Especiais (D)**
- https://api-publica.transferegov.gestao.gov.br/especiais/docs ; https://api-publica.transferegov.gestao.gov.br/ ; comunicado https://www.gov.br/transferegov/pt-br/ferramentas-gestao/api-de-dados-abertos-transferegov.br.
- Importar emendas, planos de ação/trabalho, beneficiário, valores, repasses e execução/documentos quando expostos. Grão por plano e parcela/evento; preservar códigos de plano/proposta e emenda separados.
- Descobrir OpenAPI/modelo via portal oficial; extrair filtros, paginação, relações e datas. Nova API publicada em 2026: não usar endpoints legados sem teste. Aceite: reconstruir cadeia emenda → plano → repasse com chaves oficiais e teste de paginação. Atualização diária proposta.

**FED-03 — Transferegov, Gestão de Parcerias (D)**
- https://api-publica.transferegov.gestao.gov.br/parcerias/docs. Programas, instrumentos, gestão financeira, planos, prestação de contas conforme campos publicados. Usar filtros de localidade, tipo, órgão, período suportados; descobrir identificadores de instrumento e relações. Não confundir convênio com emenda. Aceite: vincular instrumento a repasse e programa usando IDs oficiais, registrar ausência de vínculo emenda quando não declarado.

**FED-04 — Transferegov, Discricionárias e Legais (D)**
- https://api-publica.transferegov.gestao.gov.br/discricionarias/docs ; https://api-publica.transferegov.gestao.gov.br/downloads. API de atos preparatórios (programas, propostas, metas e vínculos disponíveis); CSV para ciclo dos instrumentos. Guardar manifest/arquivos, dicionários e schema fingerprint. Construir joins por chaves reais do modelo baixado, não por nomes de arquivos presumidos. Aceite: recorte territorial completo com contagem de entradas, saídas e órfãos; medir sobreposição FED-03.

**FED-05 — Fundo a Fundo (D, expansão)** — API indicada no catálogo Transferegov acima. Coletar plano/programa/repasse de fundos e vínculo a emenda somente quando comprovado. Descobrir URL e cobertura via link oficial; não somar transferências gerais ao painel de emendas.

**FED-06 — Tesouro Transparente (D, conferência)** — https://www.tesourotransparente.gov.br/ckan/dataset/emendas-parlamentares-individuais-e-de-bancada. Série de repasses individuais/bancada para entes; servir como benchmark por período e ente, não novo fato somável. Atualização conforme publicação.

## Estadual (Santa Catarina)
**SC-01 — SC Transferências / CGE (D para CSV anunciado; acesso direto pendente)**
- https://www.cge.sc.gov.br/sctransferencias/ ; https://www.cge.sc.gov.br/cge-publica-dados-abertos-das-transferencias-voluntarias/ ; https://consultas.sctransferencias.cge.sc.gov.br/dados-abertos .
- A publicação datada de 22/09/2023 descreve CSVs de 2012–2023; verificar atualização atual e se emendas/convênios simplificados estão incluídos. O endpoint direto não abriu nesta pesquisa. Navegação oficial: Consulta às Transferências Voluntárias → Dados Abertos; se não houver automação autorizada, importar exportação manual com metadados.
- Dados-alvo: proposta, instrumento, tipo, concedente, beneficiário, objeto, portaria, processo, valor previsto/repassado, vigência, despesas, prestação de contas. Capturar código do convênio preservando zeros e formato (ex. padrão 2023TE...). Aceite: amostra de 3 instrumentos no recorte piloto; lacunas registradas sem assumir ausência de recurso.

**SC-02 — Transparência estadual/SEF-SIGEF (P)** — https://www.transparencia.sc.gov.br/ ; https://www.sef.sc.gov.br/. Buscar consultas de emendas impositivas e execução estadual (empenho, liquidação, pagamento, favorecido, fonte, ano, documento). Identificar exportação/API oficial, filtros e chaves de documento e emenda; validar relação com instrumento SC-01. Não assumir que integração interna SIGEF/ALESC seja pública. Atualização diária pretendida; fallback exportação manual.

**SC-03 — ALESC, Portal de Emendas (P/I)** — https://emendas.alesc.sc.gov.br/inicio ; https://alesc.sc.gov.br/agencia/noticia/alesc-desenvolve-plataforma-digital-para-ampliar-transparencia-no-repasse-d/. Dados-alvo: emenda, exercício, parlamentar/bancada, destinatário, plano de trabalho e status. A área municipal pode requerer conta; usar apenas exportações públicas ou acesso institucional autorizado, nunca credenciais de terceiros. Referência normativa anual 2026: https://leis.alesc.sc.gov.br/ato-normativo/53110 (não implica API pública). Aceite: rastrear registro ao documento original.

**SC-04 — Diário Oficial estadual (P)** — https://portal.doe.sea.sc.gov.br/. Buscar portaria, extrato, retificação, convênio e aditivo por identificadores; arquivar URL, edição, data, página, hash e texto localizado. OCR somente quando documento sem texto, com conferência. Não atribuir valor automaticamente sem evidência contextual. Frequência diária/semana conforme operação.

**SC-05 — TCE/SC Farol (D para exportação; P para automação)** — https://paineistransparencia.tce.sc.gov.br/extensions/appEmendasParlamentares/index.html ; https://www.tcesc.tc.br/tcesc-amplia-painel-de-emendas-parlamentares-com-mais-dados-e-transparencia ; https://www.tcesc.tc.br/radiover/69249. Painel agrega origens federal, estadual e municipal; divulgação oficial informa exportação e atualização diária, histórico desde 2015 e rastreabilidade ampliada para pagamentos a partir de 2026. Exportar tabelas por exercício, origem e município/beneficiário, e fornecedores quando disponível; guardar definição e filtros da exportação. O painel é dinâmico, API/automação não comprovada. Dados municipais declarados no e-Sfinge e outras fontes já consolidadas são evidências secundárias; não contabilizar novamente valores de CGU/SC/município. Cuidado: sede de OS pode não ser local de execução.

## Municipal: Imbituba (adapter por município/provedor)
**MUN-01 — Portal da Transparência IPM Atende.Net (P)** — https://imbituba.atende.net/transparencia/ ; https://imbituba.atende.net/cidadao/acesso-informacao. Investigar menus Receitas, Despesas, Convênios, Contratos e emendas, incluindo entidades municipais e fundos; exportações oficiais CSV/XLSX se disponíveis. Capturar por exercício/unidade/órgão/receita/fonte, documento de empenho, liquidação e pagamento, favorecido, data, valor, estornos e histórico. Confirmar se há campo de emenda ou vínculo contábil; sem ele mostrar despesa como não atribuída. Nenhum endpoint IPM confirmado; fallback exportação manual autorizada. Não contornar login/captcha nem reutilizar endpoint privado.

**MUN-02 — Diário Oficial/LOA/Emendas (P)** — https://imbituba.atende.net/cidadao/pagina/diario-oficial-municipal ; https://diariomunicipal.sc.gov.br/ ; https://www.imbituba.sc.leg.br/. Página da prefeitura possui seções de emendas parlamentares, LOA, contratos e convênios. Rastrear anexos da LOA por exercício, emendas individuais/bancada, alterações, remanejamentos, impedimentos e planos publicados; obter lei/edição/página e hash. Separar proposição de emenda aprovada/autorizada; não presumir status atual apenas pelo texto original. Aceite: reproduzir número, autor, objeto e valor de emendas municipais com documento oficial. Não foi localizado nesta pesquisa um download integral estruturado de emendas 2026.

**MUN-03 — Google Sheets Setor de Convênios (I)** — acesso somente leitura. Metadados e amostras foram consultados na conversa anterior. Identificador e range configurados por tenant em secret/config privado. Importar seis abas descritas em `04-ingestao.md` e, posteriormente, abas obras/prestação de contas. Evidência administrativa, não prova de empenho ou repasse. Não importar conta bancária/CPF/telefones no MVP, nem publicar linhas internas no repositório. Atualização diária ou sob demanda, com snapshot consistente e hash.

## Complementares (fase posterior)
- **AUX-01 PNCP** https://www.gov.br/pncp/ ; https://pncp.gov.br/manual/pt-br/latest/singlehtml/ — contratos, licitações e documentos oficiais; ID PNCP e órgão. Vínculo financeiro apenas se explícito/documentado. API de consulta, sem escrita.
- **AUX-02 Siconfi** https://apidatalake.tesouro.gov.br/docs/siconfi/ ; https://www.tesourotransparente.gov.br/consultas/consultas-siconfi/siconfi-api-de-dados-abertos — MSC/DCA/RREO para conferência agregada; não emenda individual por padrão.

## Gate de discovery obrigatório (cada fonte)
Entregar `docs/sources/<id>/`: URL efetiva de download/endpoint, data da verificação, documentação e licença, escopos autorizados, autenticação, limites, método/paginação, filtro IBGE/CNPJ, grão e chaves, lista de campos com tipo/nulabilidade e status, esquema de amostra anonimizada + hash, frequência real, cobertura inicial/final, política de retificação, erros/429/retry, evidências e contagem comparativa. Se dados não acessíveis: marcar MANUAL_ONLY/UNAVAILABLE e implementar importação oficial, sem inventar APIs. O adapter só muda para VERIFIED após smoke real e amostra reconciliada. Guardar resultado da pesquisa e decisão por fonte.
