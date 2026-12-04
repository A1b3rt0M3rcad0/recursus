# RECURSUS

Plataforma de dados e inteligência sobre recursos públicos. O repositório contém o harness de desenvolvimento e a fundação da aplicação; os módulos de domínio são implementados pelos tickets correspondentes. R-005 estabelece identidade geográfica e chaves de tenant; R-006 adiciona autenticação e isolamento do acesso privado.

## Stack inicial

- API Go 1.27.4 com Gin e pgx.
- Web React 19, TypeScript 6 e Vite 8.
- PostgreSQL 18.1 e volume Docker local para arquivos raw.
- Docker Compose para iniciar a API, o web e o banco.

## Inicialização local

Pré-requisitos: Git, Docker com Docker Compose v2, Node.js 24 e npm 11. A toolchain Go é fixada e executada na imagem Docker pelo Makefile.

```sh
cp .env.example .env
make dev
```

A web fica em http://localhost:5173 e a API em http://localhost:8084. O PostgreSQL é publicado em localhost:5433. `POSTGRES_PASSWORD` e `DATABASE_PASSWORD` no arquivo local são placeholders públicos para desenvolvimento; substitua-os em ambientes privados. O usuário administrativo do banco inicializa o schema; a API conecta como `recursos_api`, membro de `recursos_app` (`NOLOGIN`). Não use superusuário para a API em ambiente privado.

- GET /healthz confirma que o processo da API está ativo.
- GET /readyz confirma conexão com o PostgreSQL e compatibilidade com a versão 3 do schema.
- GET /v1/tenants/{tenant_id} é privado e exige JWT OIDC válido com `tenant:read`, papel permitido e tenant atribuído. Configure `OIDC_ISSUER`, `OIDC_AUDIENCE` e `OIDC_JWKS_URL` a partir do provedor escolhido. Se estiverem ausentes, a rota retorna 503; se só parte estiver configurada, a API não inicia. `.env.example` não inclui tokens nem chaves privadas.
- O volume raw-storage, montado em /data/raw, reserva storage de filesystem local para o ticket de ingestão; este bootstrap ainda não grava arquivos nele.
- O serviço web encaminha /api/* para a API.

## Geografia, identidade e tenancy

Municípios usam o código IBGE de sete dígitos como identidade; nomes e aliases podem se repetir. Entidades públicas e autores usam `(identity_namespace, external_key)`, e o mesmo código em namespaces distintos representa registros distintos. Beneficiário e território de execução são referências diferentes. Dados públicos de município/entidade são compartilhados; evidências e decisões privadas permanecem associadas ao tenant.

O acesso privado valida principal OIDC, exige papel e scope, confere UUID do tenant na aplicação e aplica RLS no Postgres. A regra de município pode restringir mais o escopo. REST e MCP deverão reutilizar os serviços/policies de aplicação; o servidor MCP será implementado em R-023.

O contrato versionado de claims, papéis, scopes, RLS e auditoria está em [security.md](docs/planning/recursos/contracts/security.md). O servidor REST não valida um provedor OIDC específico até que issuer, audience e JWKS sejam configurados no ambiente.

O adapter IBGE consome um JSON no formato candidato do catálogo; o schema e os valores da origem não foram reobservados porque a saída do workspace foi bloqueada antes de TLS. A fixture do adapter é sintética e não comprova o código 4207304 na origem.

Volumes novos inicializam as migrações 000001, 000002 e 000003, além do papel de conexão da API. Volumes criados pelo R-005 mantêm o administrador `recursos`, mesmo que o Compose novo defina `POSTGRES_USER=recursos_admin`; essa variável não altera roles de um volume existente. Para atualizar um volume da versão 2 criado pelo R-005, aplique 000003 como o administrador original e execute o script idempotente de role da API:

```sh
docker compose --env-file .env up -d --build postgres
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000003_auth_audit.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres sh /docker-entrypoint-initdb.d/000004_create-api-role.sh
```

Para um volume ainda na versão 1, aplique primeiro `migrations/000002_geography_tenancy.sql` com o mesmo comando `psql`, seguido de `000003_auth_audit.sql`. Confirme a versão em `schema_migrations` antes e depois; não reaplique migrations já registradas. O script de role lê `DATABASE_PASSWORD` do ambiente do serviço Postgres, não imprime seu valor e pode ser repetido. Migrations futuras em volumes existentes continuam exigindo procedimento explícito até que um runner geral seja implementado.

Comandos de qualidade e build:

```sh
make lint
make test
make build
make ci
make schema-migration-test
make smoke
make down
```

`make smoke` sobe um projeto Compose isolado chamado `recursos-smoke`, consulta health/ready, valida o proxy da web e confirma que a rota privada fecha com 503 quando OIDC não está configurado. Remove apenas os containers e volumes desse projeto. Para usar portas diferentes, passe `SMOKE_API_PORT`, `SMOKE_WEB_PORT` e `SMOKE_POSTGRES_PORT`; para desenvolvimento paralelo, use `make dev PROJECT_NAME=recursos-outro`.

## Proteção de branch recomendada

Para master, exigir pull request e os checks obrigatórios application e secrets antes de permitir merge.

## Harness de desenvolvimento

Pré-requisitos adicionais: Python 3.11.5–3.14 com venv e Rust/Cargo 1.91+ já instalados. Rede para GitHub, npm, PyPI e crates.io. Bibliotecas de sistema para Chrome devem existir previamente. O bootstrap não instala dependências do sistema.

```sh
python3 scripts/harness.py bootstrap
python3 scripts/harness.py doctor
python3 scripts/harness.py smoke
```

As dependências e os clones fixados ficam em .harness/; skills ficam em .agents/skills/. Não use instaladores globais. Leia AGENTS.md e a documentação em docs/planning/recursos. No Codex, revise e confie nos hooks locais pelo mecanismo nativo (/hooks, quando disponível).

O bootstrap é explícito (sem downloads automáticos a cada sessão). Use o comando local run para executar ferramentas; o doctor não instala nada. A licença do RECURSUS é source-available, exclusivamente não comercial; dependências e dados externos mantêm suas licenças próprias.
