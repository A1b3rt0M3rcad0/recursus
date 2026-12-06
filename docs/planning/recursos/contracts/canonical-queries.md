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
