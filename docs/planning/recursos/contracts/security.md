# Contrato de segurança da API

Este contrato descreve a autenticação e a autorização da primeira superfície REST privada. Um provedor OIDC específico ainda precisa ser selecionado e configurado por ambiente; issuer, audience e URL JWKS não são credenciais nem valores padrão do repositório.

## Cliente OIDC do navegador

O web usa cliente OIDC público com Authorization Code + PKCE e nonce; não recebe `client_secret`. `VITE_OIDC_ISSUER`, `VITE_OIDC_CLIENT_ID` e, opcionalmente, `VITE_OIDC_SCOPE` são valores públicos de build. O escopo padrão do navegador é `openid profile email funding:read`. O provedor deve registrar `/auth/callback` como redirect URI e `/login` como post-logout redirect URI na origem publicada. Issuer sem HTTPS só é permitido em `localhost`/`127.0.0.1`. Sem issuer ou client ID válidos, o web mantém a tela sem sessão e não chama a API privada.

O shell encaminha requests por `/api` na mesma origem; o bearer access token nunca é persistido em URL ou incluído em logs pelo cliente. A API valida assinatura, issuer, audience e claims conforme este contrato e continua negando por padrão quando OIDC de servidor não está configurado.

## Token de acesso

A API aceita somente JWT assinado com `RS256`, usando `kid` publicado no JWKS configurado. A chave pública é buscada por HTTPS, limitada a 1 MiB e armazenada em cache por cinco minutos. Redirecionamentos do JWKS são recusados. Um `kid` novo força atualização imediata do JWKS, com no máximo uma atualização por cinco segundos. Algoritmos alternativos, tokens opacos, claims JSON duplicados e chaves RSA menores que 2048 bits são recusados.

Claims obrigatórios:

| Claim | Forma | Regra |
|---|---|---|
| `iss` | string | Igual ao `OIDC_ISSUER` configurado. |
| `aud` | string ou lista de strings | Deve incluir `OIDC_AUDIENCE`. |
| `sub` | string | Identificador do ator, máximo de 255 bytes. |
| `iat`, `exp` | NumericDate | `exp` deve estar no futuro; TTL máximo de usuário 24h. |
| `actor_type` | `user` ou `service_account` | Distingue ator humano de conta de serviço. |
| `roles` | lista | Papéis conhecidos; papéis desconhecidos invalidam o token. |
| `scope` | string separada por espaços | Scopes concedidos ao token; não substituem RBAC. |
| `tenant_ids` | lista de UUIDs | Tenants atribuídos. Vazia somente para `platform_admin`. |

`client_id` é obrigatório em contas de serviço, cujo TTL máximo é 15 minutos. `municipality_ibge` é opcional; quando presente deve ser um código IBGE válido de sete dígitos e limita leituras ao município correspondente. O emissor deve assinar os claims de tenant e município; valores fornecidos em query, path ou pelo conteúdo MCP nunca criam autorização.

Para `raw_artifact` e `observation`, o claim municipal filtra a leitura por `municipality_ibge`; registros sem código associado não ficam visíveis nesse escopo. Para CSV, a ingestão deriva o código de todas as linhas brutas, rejeita valores ausentes, divergentes ou mistos e confere qualquer código declarado nos campos normalizados. A classificação lê o upload em streaming a partir de staging privado e só promove o blob após validação; ingestão e reprocessamento compartilham quatro slots na rota e no serviço, cada espera termina em 10 segundos e indisponibilidade por capacidade responde 503 com evento de auditoria `artifact_capacity`. O servidor encerra leituras de requisição após 15 minutos. Ambos os leitores CSV limitam cada registro a 1 MiB e 4096 colunas, inclusive CSVs sem coluna municipal. Outros formatos não podem declarar um município; sem classificação verificável, ficam sem associação municipal e ocultos de principals com claim municipal. Reprocessamento lê o raw verificado por checksum e confere o município extraído; RLS repete o limite no Postgres. `platform_admin` em conta de serviço não contorna a policy de leitura.

Todos os itens `OIDC_ISSUER`, `OIDC_AUDIENCE` e `OIDC_JWKS_URL` devem estar definidos juntos. Sem os três, health/readiness continuam disponíveis e rotas privadas retornam 503. Se só parte estiver configurada, a API não inicia.

## Política de acesso

Scopes e papéis são ambos obrigatórios. A política compartilhada em `internal/domain/authorization` e o serviço de aplicação `internal/application/tenants` são independentes de transporte.

| Scope | Papéis humanos | Contas de serviço |
|---|---|---|
| `tenant:read` | tenant_reader, analyst, approver, source_operator, auditor, tenant_admin, platform_admin | Os mesmos, exceto approver, tenant_admin e platform_admin. |
| `tenant:write` | tenant_admin, platform_admin | Negado. |
| `reconciliation:read` | tenant_reader, analyst, approver, auditor, tenant_admin, platform_admin | Os mesmos, exceto approver, tenant_admin e platform_admin. |
| `reconciliation:propose` | analyst, platform_admin | analyst, se atribuído pelo emissor. |
| `reconciliation:approve` | approver, platform_admin | Negado. |
| `reconciliation:apply` | analyst, platform_admin | analyst, se atribuído pelo emissor; registra resultado/readback e não chama sistemas externos. |
| `source:sync` | source_operator, platform_admin | source_operator. |
| `audit:read` | auditor, platform_admin | auditor, se atribuído pelo emissor. |

O acesso de plataforma é explícito no papel `platform_admin`. Outros atores precisam de atribuição do UUID tenant no claim. Políticas negam por padrão scopes desconhecidos, papel ausente, tenant não atribuído e identificadores malformados.

Uma conta de serviço com `source_operator` e `source:sync` pode publicar observações em datasets públicos. A permissão aplica-se somente à ingestão de `raw_artifact` e `observation`; RLS exige o sinal transacional `app.public_source_ingestor`, derivado dos claims validados. Essa conta não pode cadastrar fonte/dataset, usar papel `platform_admin` ou contornar os limites de tenant e município.

## REST e persistência

`GET /v1/tenants/{tenant_id}` exige `tenant:read` e um papel permitido. Retorna somente `id`, `name` e `municipality_ibge`. Respostas de erro privadas contêm `code`, `message` e `request_id`; nenhuma resposta expõe claims, token, SQL ou dados de outro tenant.

O serviço de aplicação autoriza antes de consultar o adapter. O adapter inicia transação, faz `SET LOCAL ROLE recursos_app`, define escopos somente naquela transação e consulta a linha por UUID. A política RLS forçada na tabela `tenant` aplica tenant e município de novo no PostgreSQL; sem contexto, não há linhas visíveis. `recursos_app` é `NOLOGIN`, tem somente `SELECT` em tenant e somente `INSERT` em auditoria. A conta de conexão `recursos_api` é membro desse papel e não deve ser superusuária.

O MCP ainda não tem servidor neste estágio; R-023 implementará a superfície Streamable HTTP. Adaptadores de REST e MCP devem chamar os mesmos serviços/policies de aplicação e registrar o mesmo tipo de evento de auditoria. R-006 não declara handshake ou tools MCP testados.

## Auditoria

Cada chamada privada gera um `request_id` aleatório de 128 bits. O evento persistido contém transporte, ator, tenant solicitado, ação, recurso, resultado e código de motivo. Não contém bearer token, cabeçalho de autorização, corpo, query string, claims integrais ou mensagem de erro interna. O papel da API não tem `SELECT`, `UPDATE` ou `DELETE` em `audit_event`. Se a auditoria não puder ser persistida, a API não retorna o dado privado.

Eventos REST usam `transport=rest`, MCP usa `transport=mcp` e trabalhos de sincronização usam `transport=worker`. O endpoint de leitura de auditoria será definido em issue próprio.
