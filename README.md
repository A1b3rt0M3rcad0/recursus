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
- GET /readyz confirma conexão com o PostgreSQL e compatibilidade com a versão 8 do schema.
- GET /v1/tenants/{tenant_id} é privado e exige JWT OIDC válido com `tenant:read`, papel permitido e tenant atribuído. Configure `OIDC_ISSUER`, `OIDC_AUDIENCE` e `OIDC_JWKS_URL` a partir do provedor escolhido. Se estiverem ausentes, a rota retorna 503; se só parte estiver configurada, a API não inicia. `.env.example` não inclui tokens nem chaves privadas.
- `POST /v1/sources` e `POST /v1/sources/{source_id}/datasets` registram fontes e datasets e exigem `platform_admin` + `source:sync`. O dataset exige manifesto com versões de adapter/schema, `auth_ref` (somente `none` ou referência `ref:...`), cobertura, paginação, cadência, chaves, fuso, licença e visibilidade. `GET` nos mesmos caminhos exige `tenant:read` e `X-Tenant-ID` autorizado. O catálogo não armazena credenciais.
- `POST /v1/sources/{source_id}/datasets/{dataset_id}/artifacts` recebe multipart com `metadata` JSON e `file`, exige `source:sync` e `X-Tenant-ID`; o dataset define visibilidade. Dataset privado só grava no tenant autorizado; publicação exige `platform_admin`. SHA-256 é calculado no servidor, nomes de arquivo do cliente não viram caminhos e upload é limitado por `RAW_ARTIFACT_MAX_BYTES` (10 MiB por padrão). Ingestão e reprocessamento compartilham quatro slots na rota e no serviço; cada espera termina após 10 segundos, quando a API responde 503 e audita `artifact_capacity`. A leitura total de uma requisição termina após 15 minutos. A ingestão valida por streaming em staging privado e só promove o blob após a classificação. Os parsers CSV limitam cada registro a 1 MiB e 4096 colunas.
- `GET /v1/artifacts/{artifact_id}` retorna observação, proveniência, versão, metadados, cobertura e hash; `/content` recupera o raw após checagem de tenant, município, verificação integral do checksum e auditoria. Em CSVs, a ingestão deriva o município de todas as linhas e rejeita código declarado divergente, linhas sem código e mistura de municípios; campos de metadata não definem o limite de acesso. Outros formatos não podem declarar município e permanecem sem associação municipal, invisíveis a principals com claim municipal. `POST /v1/artifacts/{artifact_id}/observations` é o endpoint legado e suporta CSV com cabeçalho e uma linha; reenvio da mesma versão de mapping é idempotente.
- Importações manuais em lote usam `POST /v1/sources/{source_id}/datasets/{dataset_id}/imports` com multipart `metadata` (JSON) e `file`, exigem `source:sync` e `X-Tenant-ID` autorizado. O JSON de metadata contém `mapping_version`, `entity_type` e `parser` (content type, encoding, delimitador/aba/cabeçalho, colunas, identificador e layouts de data). São aceitos CSV, JSON como array de objetos e XLSX; o upload respeita `RAW_ARTIFACT_MAX_BYTES` (10 MiB por padrão) e o parser limita o arquivo a 64 MiB, 10.000 linhas, 4.096 colunas, 250.000 células e 1 MiB por registro. CSV/JSON são lidos em fluxo a partir do staging privado. UTF-8/Latin-1, datas com layouts explícitos e valores BRL sem conversão por ponto flutuante são normalizados; identificadores numéricos são rejeitados para preservar zeros à esquerda. Colunas duplicadas e schema inválido falham antes da promoção do raw; datas/valores inválidos e conflitos de chave ficam em quarentena com número de linha e códigos de erro sem incluir valores de origem. O preview retorna contagens e status por linha; `POST /v1/manual-imports/{id}/commit` publica as linhas aceitas em transação, e `POST /v1/manual-imports/{id}/reprocess` aplica outro mapping versionado ao raw original. Mesmo arquivo/configuração é idempotente; mesma versão com configuração diferente retorna conflito. `GET /v1/manual-imports/{id}` lê o preview, `/content` baixa o raw após autorização e verificação integral do checksum. Dataset público exige `platform_admin`. Raw artifacts, imports e observations são append-only no Postgres, exceto a transição única de preview para commit; blobs ficam em `/data/raw` com diretórios `0700`, arquivos `0600`, chave por SHA-256, auditoria transacional e RLS por tenant e município.
- O serviço web encaminha /api/* para a API.

## Geografia, identidade e tenancy

Municípios usam o código IBGE de sete dígitos como identidade; nomes e aliases podem se repetir. Entidades públicas usam `(identity_namespace, external_key)`; autores usam `(jurisdiction, identity_namespace, external_key)` para manter códigos iguais em jurisdições diferentes. Beneficiário e território de execução são referências diferentes. Dados públicos de município/entidade são compartilhados; evidências e decisões privadas permanecem associadas ao tenant.

O acesso privado valida principal OIDC, exige papel e scope, confere UUID do tenant na aplicação e aplica RLS no Postgres. Quando o principal contém `municipality_ibge`, RLS e autorização de escrita limitam raw artifacts e observations àquele município; a classificação CSV é calculada em todas as linhas antes da persistência, e registros sem município associado não são visíveis nesse escopo. Contas de serviço não podem usar `platform_admin` para contornar a policy de leitura. REST e MCP deverão reutilizar os serviços/policies de aplicação; o servidor MCP será implementado em R-023.

O contrato versionado de claims, papéis, scopes, RLS e auditoria está em [security.md](docs/planning/recursos/contracts/security.md). O servidor REST não valida um provedor OIDC específico até que issuer, audience e JWKS sejam configurados no ambiente.

O adapter IBGE consome um JSON no formato candidato do catálogo; o schema e os valores da origem não foram reobservados porque a saída do workspace foi bloqueada antes de TLS. A fixture do adapter é sintética e não comprova o código 4207304 na origem.

Volumes novos inicializam as migrações 000001 a 000008, além do papel de conexão da API. Volumes criados pelo R-005 mantêm o administrador `recursos`, mesmo que o Compose novo defina `POSTGRES_USER=recursos_admin`; essa variável não altera roles de um volume existente. Para um volume já na versão 5, aplique as migrations 000006 a 000008 em ordem como o administrador original:

```sh
docker compose --env-file .env up -d --build postgres
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000006_canonical_amendments.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000007_financial_events.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000008_manual_imports.sql
```

Para atualizar um volume da versão 3 criado pelo R-006, aplique `000004_sources_artifacts.sql` como o administrador original:

```sh
docker compose --env-file .env up -d --build postgres
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000004_sources_artifacts.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000005_sync_jobs.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000006_canonical_amendments.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000007_financial_events.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000008_manual_imports.sql
```

Para atualizar um volume da versão 2 criado pelo R-005, aplique 000003 e depois 000004; execute o script de role da API após 000003:

```sh
docker compose --env-file .env up -d --build postgres
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000003_auth_audit.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres sh /docker-entrypoint-initdb.d/000009_create-api-role.sh
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000004_sources_artifacts.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000005_sync_jobs.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000006_canonical_amendments.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000007_financial_events.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000008_manual_imports.sql
```

Para um volume ainda na versão 1, aplique `000002_geography_tenancy.sql`, depois `000003_auth_audit.sql`, execute o script do role da API e por fim aplique `000004_sources_artifacts.sql`:

```sh
docker compose --env-file .env up -d --build postgres
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000002_geography_tenancy.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000003_auth_audit.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres sh /docker-entrypoint-initdb.d/000009_create-api-role.sh
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000004_sources_artifacts.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000005_sync_jobs.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000006_canonical_amendments.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000007_financial_events.sql
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000008_manual_imports.sql
```

Confirme a versão em `schema_migrations` antes e depois; não reaplique migrations já registradas. O script de role lê `DATABASE_PASSWORD` do ambiente do serviço Postgres, não imprime seu valor e pode ser repetido. Migrations futuras em volumes existentes continuam exigindo procedimento explícito até que um runner geral seja implementado.

Para atualizar um volume existente da versão 7, aplique a migration 000008 como o administrador original do banco:

```sh
docker compose --env-file .env up -d --build postgres
docker compose --env-file .env exec -T -e POSTGRES_USER=recursos postgres psql -v ON_ERROR_STOP=1 -U recursos -d recursos < migrations/000008_manual_imports.sql
```

Se o administrador do volume tiver outro nome, substitua `recursos` pelo usuário original.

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

`make smoke` sobe projetos Compose isolados: `recursos-smoke` valida health/ready e a superfície sem OIDC; `recursos-source-smoke` usa issuer e dados sintéticos para exercitar catálogo, ingestão, checksum, reprocessamento, limites, RLS e auditoria; `recursos-canonical-smoke` persiste emendas, autores, alocações, instrumentos, vínculos, documentos e prestação de contas, validando N:N, histórico e ausência de multiplicação de valores. Remove os containers e volumes desses projetos. Para usar portas diferentes, passe `SMOKE_API_PORT`, `SMOKE_WEB_PORT` e `SMOKE_POSTGRES_PORT`; o smoke de fontes aceita `SOURCE_SMOKE_API_PORT`, `SOURCE_SMOKE_WEB_PORT`, `SOURCE_SMOKE_POSTGRES_PORT` e `SOURCE_SMOKE_OIDC_PORT`.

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
