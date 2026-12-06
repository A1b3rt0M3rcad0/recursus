# 08 — Dashboard e experiência de uso

Interface React/TypeScript, português BR, desktop operacional e responsiva, sem dependência de IA. Shell: sidebar, seletor UF/município/exercício, filtros persistidos na URL, data da última atualização/cobertura, busca global, tema claro/escuro opcional. Formatação BRL e data pt-BR; usar decimal sem arredondamento prematuro. WCAG 2.2 AA como meta de projeto: contraste, teclado, labels, foco, tabelas alternativas para gráficos. Sem cores como único indicador de estado.

### Shell inicial e autenticação (R-025)

A aplicação web usa OIDC Authorization Code com PKCE e nonce. O cliente é público e não recebe nem armazena client secret; chamadas à API usam o access token no cabeçalho Bearer. O provedor e cliente são configurados no build do web por `VITE_OIDC_ISSUER` e `VITE_OIDC_CLIENT_ID`; `VITE_OIDC_SCOPE` é opcional e, por padrão, vale `openid profile email funding:read`. Registre no provedor o callback `${origin}/auth/callback` e o retorno após logout `${origin}/login`. Em produção, o issuer deve usar HTTPS. Sem issuer ou client ID, a tela de login explica que a autenticação ainda não está configurada e não inicia chamadas privadas.

O shell inicial publica `/overview`, `/amendments`, `/amendments/:id` e `/sources`; links de navegação preservam os filtros reconhecidos na query string. A origem `/api` é encaminhada pelo Nginx para a API. Campos financeiros ausentes ou com cobertura incompleta permanecem “desconhecidos”; zero é exibido somente quando a API informa um valor zero.

| Rota | Conteúdo | Interações / aceite |
|---|---|---|
| `/overview` | KPIs destinado, autorizado, repassado, recebido, executado, saldo estimado; séries por exercício, esfera de origem e área | drilldown preserva filtros; totais conciliam com tabela; cartões mostram desconhecido e cobertura |
| `/amendments` | código, ano, esfera de origem, autor, beneficiário, município papel, objeto, valor, status, fonte | busca, multi-filtro, paginação server-side, exportação; clique abre detalhe |
| `/amendments/:id` | cabeçalho + valores por estágio + timeline, destinações, instrumentos, transferências, execução, documentos, vínculos, histórico | comparar fontes por campo; distinguir confirmados/candidatos; abrir evidência; valores não duplicam |
| `/agreements` e detalhe | instrumento, proposta, tipo, concedente, vigência, valor global/repasse/contrapartida, prestação de contas | filtro vencimento, modalidade, fonte, status, documentos e aditivos |
| `/transfers` | repasse por parcela, concedente, beneficiário, instrumento, data, valor | distinguir recebido vs pago origem, reversões; link para documento |
| `/financial` | eventos de origem/local por estágio e atribuição | filtros, saldo e data de corte; despesa sem vínculo explicitamente separada |
| `/authors` | autor individual/bancada, histórico, partido/mandato por data quando disponível | agregação sem duplicar coautoria; visualizar por origem/exercício |
| `/territory` | UF/município, beneficiário vs local execução, distribuição por função | tabela hierárquica; mapa opcional apenas com geometrias IBGE verificadas; per capita fora do MVP |
| `/links` | recursos vinculados a projetos externos e sem vínculo confirmado | agrupar por sistema/ID; valores parciais; link externo autorizado; aprovar/revogar com evidência |
| `/reconciliation` e detalhe | fila de divergências, candidatos, compare lado a lado, evidências, proposta, revisão e resultado | ações condicionadas a papel, histórico antes/depois, rejeitar com justificativa; sem mutação direta no CONGRES |
| `/accountability` | prazos e status de prestação de contas | calendário/lista com alertas, fontes e datas de vigência |
| `/sources` | catálogo, cobertura, atualizações, última tentativa, erro, contagens, qualidade | detalhes de execução, sincronizar com permissão, importar arquivo, preview/quarentena |
| `/audit` | ações, revisões, evidências | filtro por ator/entidade, export restrito |
| `/settings` | tenants, usuários, escopos, fontes e integrações | não exibir secrets; teste de conexão redigido |

## Wireframe textual de detalhe
```
Emenda [código] · [esfera] · [exercício]     [Status oficial] [Cobertura]
Objeto original | autor(es) | beneficiário | município (papel)
[Autorizado] [Destinado] [Repasse] [Recebido] [Pago local] [Saldo estimado]
Visão geral | Destinações | Instrumentos | Execução | Vínculos | Fontes | Histórico
Tabela/timeline: data | estágio | valor | documento | fonte | confiança
Conflitos por campo: fonte A / fonte B / valor selecionado / motivo
```

## Estado e desempenho
Skeleton/loading, empty (nenhum registro no recorte), unknown (sem cobertura), partial/stale, erro recuperável, sem permissão. Não confundir vazio com zero. Gráficos de barras empilhadas apenas para categorias mutuamente exclusivas, linhas por exercício e estágio, tabela acessível de dados. Comparações de exercícios usam recorte/coverage compatíveis. MVP: KPIs, emendas, convênios, fonte/qualidade, links/reconciliação, execução simples. Export CSV com UTF-8 BOM e proteção contra formula injection; filtros, moeda, data de corte e cobertura incluídos. Testes Playwright para filtros, drilldown, auth e fluxos de aprovação; tabela virtualizada ou paginação, sem renderizar toda base.

O endpoint `GET /v1/summary/series` publica os valores autorizados e destinados agrupados por exercício e esfera de origem. Como o modelo canônico ainda não contém classificação funcional, a série por área identifica o recorte como “Área não classificada”; não se deduz área pelo texto do objeto.
