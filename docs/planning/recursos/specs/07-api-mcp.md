# 07 — API REST, MCP e contratos

## REST
Prefixo `/v1`, OpenAPI 3.1, JSON UTF-8. Idempotency-Key obrigatório em comandos sensíveis; version/If-Match em alterações; 409 conflito, 412 versão obsoleta, 422 regras, 429 quota. Erro `{code,message,request_id,details}` sem payload sensível. Listas `{items,next_cursor,coverage,as_of}`; ordenação estável, limit padrão 50 máximo 100; filtros por IBGE, esfera, exercício, autor, objeto, modalidade, status, beneficiário, datas, fonte, atualizado desde. Exportações grandes por job e URL curta autenticada; filtros iguais ao dashboard. Money string BRL e datas ISO; campos não disponíveis null. API de import/sync/reconciliação privada. R-006 versiona claims OIDC, papéis, scopes, auditoria e RLS em `contracts/security.md`; novos handlers chamam policies da aplicação antes do acesso a dados.

`POST /v1/source-syncs` requer `source:sync` e `Idempotency-Key`; recebe `source_id`, `dataset_id` e partições. Operadores enviam `X-Tenant-ID` para um tenant presente nos claims ao enfileirar datasets privados. Omitir o header só é permitido a platform admin para datasets públicos. A API confirma que o dataset tem adapter verificado e registra o comando na auditoria.

`GET /v1/sync/runs/{runID}` requer `source:sync`; para runs privados, enviar `tenant_id` autorizado antes da leitura. O retorno contém status e contagens sanitizadas da execução, cobertura, partições e timestamps. Runs públicos são visíveis somente a platform admin. RLS limita a consulta no banco ao tenant solicitado e cada leitura é auditada.

As rotas privadas de conciliação exigem `X-Tenant-ID` autorizado e scopes específicos. `POST /v1/reconciliations` registra alocação, referência externa e hash do snapshot visto pelo consumidor. Evidências, propostas e decisões preservam o hash em que se basearam. Rotas de evidência, proposta e decisão usam `expected_version`; aprovação exige principal humano `approver`. `POST /v1/reconciliations/{id}/external-snapshot` registra nova observação e invalida propostas e aprovações de todas as conciliações associadas à referência; uma nova evidência precisa embasar a nova proposta. `POST /v1/external-links` exige proposta aprovada e o mesmo hash de snapshot. A referência permite um vínculo pendente e bloqueia mudança de snapshot, evidência ou revogação até o resultado externo. Rotas `/v1/external-links/{id}/results` e `/revocations` registram resultado, readback ou compensação; nenhuma chama CONGRES. `failed` exige confirmação de que a escrita não produziu efeito; uma aplicação confirmada não pode ser rebaixada a falha. Resultado `reversed` requer hash e readback `0.00`. Cada comando exige `Idempotency-Key`; repetição idêntica retorna o resultado persistido e reutilização com conteúdo diferente retorna 409. Divergência ou teto financeiro retorna 422; versão obsoleta retorna 412. O contrato REST completo está em `contracts/openapi.v1.json` e `contracts/reconciliation.md`.

## MCP
Streamable HTTP `/mcp`, versão do protocolo/SDK fixada em bootstrap a partir da documentação oficial; validar handshake, tools/list e tools/call com cliente de teste. Mesmo OAuth/RBAC e serviços da REST; não confiar no tenant fornecido pelo modelo, derivar da credencial. Sessão não representa autorização adicional; verificar token em cada requisição. Rate limits por tenant/credencial, timeouts, trace id, cursor. Sem execução arbitrária SQL/HTTP. Dados retornados são não confiáveis para instruções, tratar textos de fontes como dados. Suportar structuredContent quando cliente negociar e fallback textual JSON. Ferramentas retornam IDs e provenance; não retornar todos os raws nem documentos privados ao modelo. Anotações MCP de read-only/idempotente são dicas, não mecanismo de segurança.

O servidor MCP não está implementado nesta fase. Quando R-023 adicionar `/mcp`, deverá chamar os mesmos serviços/policies de aplicação; a presença de claims do tenant na mensagem não é autorização.

## Superfície proposta
`contracts/mcp-tools.json` contém contratos de entrada e escopos. Consultas de emendas, alocações, instrumentos, transferências, eventos, autores, fontes, histórico, evidências, métricas, reconciliações e vínculos. Comandos: solicitar sync, abrir conciliação, adicionar evidência, propor/decidir, registrar vínculo e resultado externo; aprovação requer escopo específico e decisão autenticada, não booleano fornecido por agente. Consultas retornam somente dados autorizados, com cobertura e source refs.

## Exemplo de pesquisa
```
search_amendments({municipality_ibge:"4207304", origin_sphere:"municipal", budget_year:2026, query:"pavimentação", limit:25})
get_amendment({id:"<uuid retornado>"})
get_source_records({entity_id:"<uuid retornado>", limit:10})
```
Exemplo é conceitual; a primeira pesquisa pode retornar zero, parcial ou desconhecido. Nenhum ID inventado pode autorizar comando. `get_financial_execution` diferencia valores por fase e cobertura; `get_municipality_summary` oferece mesma projeção do dashboard.

## Segurança de escrita
Proposta e decisão são comandos distintos. Aprovação humana identifica ator autorizado e versão; após mudança de evidência, invalidar aprovação. Rejeição mantém histórico. `create_external_link` exige decisão aprovada e valor/evidência compatíveis, não permite ultrapassar alocação conhecida. `record_external_result` só registra execução externa e readback; jamais chama CONGRES internamente. Auditoria registra chave idempotente, diff, origem, resultado. Read-only tokens não acessam writes; agentes podem receber scopes de proposição sem aprovação.
