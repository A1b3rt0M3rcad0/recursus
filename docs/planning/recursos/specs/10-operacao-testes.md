# 10 — Operação, segurança e testes

## Autorização e privacidade
Papéis: public_reader (apenas informações publicadas), tenant_reader, analyst (proposta/evidência), approver (decisão), source_operator (sync/import), auditor (histórico), tenant_admin, platform_admin. Service accounts com scopes específicos e TTL. OIDC com validação issuer/audience/expiry e rotação; RBAC + filtro/row-level security por tenant, testes negativos. Tokens de API são JWT RS256 com `iss`, `aud`, `sub`, `iat`, `exp`, `actor_type`, `roles`, `scope` e `tenant_ids`; `client_id` é obrigatório para `service_account`. TTL máximo de service account: 15 minutos; usuário: 24 horas. As chaves vêm do JWKS HTTPS configurado a partir dos metadados do issuer e são atualizadas a cada cinco minutos. A API não aceita token opaco nem algoritmo alternativo. Acesso municipal usa `municipality_ibge` opcional, validado contra o código IBGE.

O papel PostgreSQL `recursos_app` é `NOLOGIN`; a conta de conexão da API deve ser membro desse papel, sem privilégios de superusuário. Leituras de tenant usam transação, `SET LOCAL ROLE` e variáveis locais de tenant/município/plataforma, aplicadas por RLS forçada em `tenant`. Sem contexto explícito, a política não retorna linhas. Eventos de auditoria são append-only para `recursos_app` (somente `INSERT`), sem token, cabeçalho, corpo ou segredo. O evento contém request id, transporte, ator, tenant, ação, recurso, resultado e código de motivo. Falha ao gravar auditoria impede a resposta privada.

Credenciais de fonte em secret manager, API keys rotacionadas, logs redigidos, nenhum segredo no frontend ou Git. Documentos internos e links privados por padrão. Dados públicos não tornam todo conteúdo de planilha publicável. Avaliar LGPD e regras de redistribuição/licença de cada fonte antes de expor dataset; minimização, retenção e acesso por necessidade. Política proposta: raw público versionado; raw privado com retenção configurável, redaction e exclusão auditada quando cabível. Não coletar dados pessoais desnecessários.

## Operação
- Docker Compose local: postgres, storage, api, worker, web. `make scheduler-smoke` usa handlers sintéticos para verificar cadência registrada, enqueue privado auditado, limites de admissão e quota concorrente, lease, retomada e limite após crash, retry/backoff, falha 401/403, idempotência, commit e snapshot. A execução de fontes reais depende dos handlers registrados pelas issues de adapter. Health `/healthz` e `/readyz`, migrations antes do deploy; readiness depende de DB e esquema compatível, não de portal externo. TLS, reverse proxy e autenticação em produção. Build multi-stage, usuário não root, dependências fixadas.
- Telemetria: métricas por source/dataset/status, duração/páginas/linhas, retry, lag, cobertura, rejeições, backlog, conflitos, queries p95, MCP calls por tool e scope. Logs estruturados com run_id/request_id/trace_id. Alertas: 2 ciclos sem sucesso, schema drift, DLQ, falha de backup, divergências críticas, alta taxa 429.
- Backups PostgreSQL diários + PITR se disponível; storage versionado, restore em staging e teste mensal. Metas propostas RPO 24h, RTO 4h (validar capacidade). Runbook: parar partição, preservar raw, diagnosticar, corrigir mapping versionado, replay, conferir contagens/indicadores, promover snapshot, registrar incidente.
- Metas de desempenho iniciais, a medir com 100k emendas/1M eventos sintéticos: API listagem p95 ≤ 700ms (50 itens), detalhe ≤ 1s, KPIs ≤ 2s cache/projeção aquecida; MCP consulta equivalente ≤ 2s excluindo rede externa; backfill não bloquear UI, limite de concorrência por fonte. Não prometer latência antes do benchmark.

## Matriz de testes
| Camada | Testes |
|---|---|
| Unit | parser pt-BR, moeda, datas, chaves, status, precedência, métricas, dedupe e casos de nulidade |
| Contract | fixtures por versão de fonte, drift, OpenAPI/schema de requests/responses, MCP handshake e tools/list/call |
| Integration | PostgreSQL real via container, migrations, locks e leases, retry, checkpoint, idempotência, rollback, tenant isolation |
| Source smoke | recorte pequeno autorizado por fonte; headers/schema, contagem e 3 registros comparados ao portal; nunca depender de rede real no CI padrão |
| End-to-end | ingest fixture→normalização→REST/MCP→dashboard→proposta→aprovação→vínculo→registro externo; mock CONGRES para writes |
| Security | token inválido, cross-tenant, scope negado, malicious text, CSV injection, SSRF, zip bomb, XSS, secret scan |
| Performance | carga sintética, backfill e leitura concorrente, tamanho de memória e SQL plans |
| UAT | gestor/convênios valida amostra de todas as esferas, divergências, saldos, cobertura, readback CONGRES autorizado |

## CI/CD e Definition of Done
Em cada PR: lint/format, testes Go com race onde aplicável, testes frontend e build, migrations em banco limpo e upgrade, contratos validados, secret/dependency scan, documentação, smoke com evidências (logs/diffs sem dados privados). Branch por issue, commits claros, PR pequena, revisão independente, sem merge antes de aceite. CI obrigatório offline por padrão; live source smoke job manual/cron com credenciais restritas. Não gravar dados reais no repo público. Após merge, registrar evidências na issue, verificar staging e iniciar dependentes. Sem claims de produção se somente mock passou.
