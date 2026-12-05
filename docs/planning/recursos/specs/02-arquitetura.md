# 02 — Arquitetura e decisões técnicas

```mermaid
flowchart TD
  F[Fontes oficiais e arquivos autorizados] --> A[Adapters por fonte]
  A --> R[Raw artifacts privados]
  A --> Q[Jobs PostgreSQL]
  Q --> N[Parser e normalização versionados]
  R --> N
  N --> V[Validação e identidade]
  V --> C[Core canônico PostgreSQL]
  V --> X[Quarentena e divergências]
  C --> S[Serviços de aplicação]
  X --> S
  S --> API[REST API]
  S --> MCP[RECURSOS MCP]
  API --> W[Dashboard React]
  MCP <--> AG[Agente externo reconciliador]
  AG <--> CM[CONGRES MCP]
  CM <--> CO[CONGRES]
```

## Stack e topologia
- Backend Go (versão estável suportada a fixar no bootstrap), Gin, pgx/GORM para persistência; migrations SQL versionadas, valores decimais exatos. PostgreSQL com pg_trgm e busca textual pt-BR. Não exigir Redis, Kafka ou banco vetorial no MVP.
- Processos `api` (REST + MCP), `worker` (scheduler/ingestão), `web` (React/TS + Vite, componentes acessíveis e ECharts). Mesmo repositório, deploys independentes; sem microserviços por módulo.
- Object storage S3 compatível para arquivos originais, compactados e documentos; metadata/checksum no PostgreSQL; local MinIO ou filesystem adapter em desenvolvimento. Nunca publicar dados reais internos no Git.
- Job queue SQL com lease, heartbeat, `FOR UPDATE SKIP LOCKED`, retry e dead letter; locks serializam claims e admissão por fonte/tenant. Admissão padrão limita partições ativas a 5.000 por fonte e 1.000 por tenant, configurável por `SYNC_MAX_ACTIVE_PARTITIONS_PER_SOURCE` e `SYNC_MAX_ACTIVE_PARTITIONS_PER_TENANT`; API responde 429 quando cheia. Uma execução manual aceita no máximo 1.000 partições. Outbox transacional para eventos; entrega pelo menos uma vez e consumidor idempotente.
- Sync runs usam `run_key` idempotente por fonte/dataset/tenant, partições duráveis e checkpoints por partição. O lease expira após crash; tentativas esgotadas por falha ou crash vão para dead letter; demais falhas permitem concluir partições irmãs antes do estado terminal do run. 401/403 persistem `stop_requested`, impedem novos claims, falham partições queued/em retry e deixam partições ativas assentarem sem novo retry; se uma lease ativa expirar após crash, a partição falha com `run_stopped_authentication` e não é reivindicada de novo. Erros são sanitizados. Entrega de alertas operacionais fica para R-029. O worker só avança cursor no commit da partição. Snapshots anteriores permanecem atuais até todas as partições do run concluírem, quando o ponteiro é promovido em transação. Retry 429 respeita `Retry-After`; 401/403 não avança cursor. Prioridade respeita limites concorrentes configuráveis por fonte e tenant.
- O scheduler só cria execuções automáticas para datasets públicos verificados com handler registrado no worker. Datasets privados são enfileirados por `POST /v1/source-syncs` com `source:sync` e `X-Tenant-ID` autorizado; datasets públicos manuais exigem platform admin. Cada adapter de fonte registra seu handler quando sua issue de implementação for entregue; o smoke do scheduler usa somente handlers sintéticos.
- Auth OIDC (provedor a selecionar), RBAC + isolamento de tenant, service accounts com escopos. REST/MCP compartilham serviços e checagens, não duplicam lógica. Dashboard sem chamadas diretas a portais.

## Limites de módulos
`geography`, `identity`, `source`, `ingestion`, `funding`, `financial`, `accountability`, `reconciliation`, `integration`, `audit`, `reporting`, `auth`. Cada módulo possui entidades/serviços/ports. Adapters implementam contracts de extração e persistência. Dependências apontam para o domínio; nenhuma importação do adapter CONGRES no core. O agente usa MCPs independentes e escreve referências genéricas no RECURSOS.

## Layout sugerido
```
cmd/api/ cmd/worker/ cmd/migrate/
internal/domain/{funding,financial,identity,source,reconciliation,...}/
internal/application/{commands,queries,ports}/
internal/ingestion/{scheduler,extract,normalize,validate,identity,publish}/
internal/adapters/{ibge,cgu,transferegov,sc_transferencias,tce_sc,imbituba,sheets,files}/
internal/infra/{postgres,blob,auth,telemetry}/
internal/transport/{rest,mcp,webhooks}/
web/ migrations/ contracts/ fixtures/ tests/ docs/ deploy/ .github/workflows/
```

## Ambientes
Local: compose, dados sintéticos, mocks de fontes. Staging: leitura real autorizada, credenciais segregadas, sem update automático de projetos. Produção: secret manager, TLS, backups, monitoramento, quotas e deploy com migrations compatíveis. A configuração de fontes (host, datasets, limites, escopo) é versionada; secrets e planilhas privadas são configuração restrita fora do código.
