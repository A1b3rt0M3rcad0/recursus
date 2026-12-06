# Contrato de busca canônica e métricas

Este contrato implementa R-020 com base em `specs/06-qualidade-e-metricas.md` e `specs/08-dashboard.md`. A camada de consulta lê emendas, autores, alocações, instrumentos, eventos financeiros e cobertura canônicos sem mutá-los.

## Filtros

- `origin_sphere`: `federal`, `state` ou `municipal`.
- `uf`: sigla brasileira em maiúsculas; inclui emendas cuja jurisdição de origem é a UF ou que tenham alocação localizada nela.
- `municipality_ibge`: código IBGE de sete dígitos na alocação ou entidade beneficiária.
- `exercise_from` e `exercise_to`: limites inclusivos do exercício orçamentário.
- `organization`: busca sem acentos e sem distinção de maiúsculas/minúsculas por concedente, recebedor ou beneficiário de instrumento com funding confirmado.
- `author_id`: UUID canônico do autor.
- `query`: trecho literal sem acentos, buscado em código, objeto, jurisdição, autores, beneficiários e instrumentos; caracteres de curinga não alteram a busca.
- `period_from` e `period_to`: datas inclusivas. Devem ser fornecidas juntas; sem período, métricas financeiras são `unknown` e seus valores ficam nulos.

Filtros territoriais restringem as alocações usadas no drill-down e nos valores destinados. A busca usa `EXISTS` para autores, organizações, alocações e instrumentos, evitando multiplicar emendas ou valores em relações muitos-para-muitos.

## Projeção e paginação

Cada resultado contém emenda, autores e alocações do recorte territorial. A ordem é determinística por `budget_year DESC, id DESC`; o cursor keyset versão 1 carrega a posição e o hash dos filtros normalizados, e é rejeitado se os filtros mudarem ou o conteúdo tiver dados extras.

Uma chamada lê a página e os indicadores na mesma transação PostgreSQL `REPEATABLE READ`, com `as_of` do snapshot. O cursor não mantém uma transação aberta entre páginas; gravações concorrentes podem alterar páginas futuras, enquanto a ordenação keyset evita deslocamento por offset.

## Catálogos e trilha de origem

`GET /v1/catalog/instruments`, `/authors`, `/transfers` e `/events` expõem os recursos ligados às emendas do recorte. As rotas com `/{resourceID}` retornam o recurso dentro do mesmo escopo e usam 404 para IDs ausentes ou fora dele. Os filtros canônicos se aplicam antes da paginação; `status` filtra o estado do instrumento ou o estágio do evento. O cursor é vinculado ao tipo, status e filtros normalizados.

O detalhe da emenda liga autores, alocações, instrumentos, prestação de contas, transferências, eventos, documentos, revisões e observações de origem. Fontes carregam o município da observação. Instrumentos compartilhados podem mostrar seus vínculos locais, mas não expõem totais agregados nem ciclos de prestação de contas sem rateio canônico por município. Transferências e eventos atribuídos a mais de um município ou a uma atribuição sem município ficam fora de respostas municipais. Metadados de observação são lidos sob a política RLS e o município efetivo do principal.

O CSV de emendas aplica os filtros e o escopo efetivo do principal, inclui BOM UTF-8 e metadados de cobertura/data de corte, e escapa células de fórmula. A resposta é uma página de até 100 linhas; `X-Next-Cursor` indica continuação.

## Indicadores

- Contagem de emendas, autores distintos e alocações vigentes do recorte. Coautoria não multiplica a contagem nem o total autorizado.
- `authorized`: soma cada valor autorizado da emenda uma vez. `destined`: soma valores de alocações únicas no recorte, sem repetir o valor global da emenda.
- `origin_paid`, `local_received` e `local_paid` são fatos diferentes. Cada evento é atribuído às alocações canônicas; reversões são abatidas na fase e no período do evento de reversão.
- O saldo estimado é `local_received - local_paid` no mesmo recorte e período; não é saldo bancário. Valores parciais ou desconhecidos não são apresentados como totais: `value` fica nulo e `completeness`, `known_records` e `eligible_records` descrevem a cobertura.
- Métricas financeiras só são completas quando todas as alocações elegíveis têm cobertura `complete` cobrindo todo o período e não há eventos financeiros incertos associados ao recorte.
- `coverage` inclui contagens por fase/estágio, período solicitado, namespaces de origem e o timestamp `as_of`. Ausência de cobertura nunca equivale a zero.

## Séries da visão geral

`GET /v1/summary/series` aplica os mesmos filtros, escopo territorial e autorização `funding:read` da consulta canônica. Retorna os valores `authorized` e `destined` agrupados por exercício orçamentário e esfera de origem, com contagem de emendas para conferir a escala. Cada grupo mantém `known_records`, `eligible_records` e `completeness`; zero completo permanece `0.00` e grupos sem cobertura permanecem com `value: null`.

A dimensão `area` é publicada no bucket `unknown` / “Área não classificada” até haver classificação funcional canônica. Não usar texto livre do objeto, secretaria ou beneficiário para inferir uma função orçamentária. Séries refletem os filtros de recorte; `period_from`/`period_to` continuam aplicáveis às métricas de eventos financeiros, não alteram montantes autorizados/destinados.

O serviço de aplicação não publica uma rota HTTP própria; R-021 define a API e sua autorização de transporte.

## Detalhe e trilha de evidências

`GET /v1/amendments/{amendmentID}` inclui `trace`: autores e mandatos quando informados, instrumentos e links de funding para alocações, ciclos de prestação de contas, transferências e eventos financeiros, documentos públicos, metadados de revisão canônica e observações de origem visíveis. Cada registro financeiro preserva fase, estágio, valor, reversão e atribuição. Consumidores não devem somar eventos de estágios diferentes nem somar transferências aos eventos. Eventos sem instrumento conhecido permanecem visíveis quando a atribuição aponta para uma alocação da emenda. O contrato não deduz vínculos pelo texto de objeto.

A API passa o município efetivo do principal para a consulta de detalhe. O funding só inclui alocações do município autorizado; eventos com atribuições fora desse recorte não entram na trilha. A transferência permanece visível quando o instrumento pertence ao recorte ou quando há evento atribuível a uma alocação autorizada. Um detalhe fora do território autorizado retorna `404` antes da leitura da trilha.

Documentos incluem entidade e papel do vínculo, identificador, URL pública quando cadastrada e observações ligadas ao documento ou à revisão do vínculo. Evidências podem ser vinculadas a emendas, alocações, instrumentos, prestação de contas, transferências e eventos financeiros. O histórico informa entidade, versão, tipo de alteração, instante e observação de origem, sem expor artefatos brutos ou campos privados de observação. `sources` resolve IDs de observação visíveis em fonte, dataset, tipo de entidade, instante e checksum. Quando uma observação não pode ser lida pelo principal, o registro ainda preserva o ID de evidência sem expor os metadados da observação.
