# RECURSUS

Plataforma de dados e inteligência sobre recursos públicos. O repositório contém o harness de desenvolvimento e a fundação da aplicação; módulos de domínio serão implementados pelos tickets correspondentes.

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

A web fica em http://localhost:5173 e a API em http://localhost:8084. O PostgreSQL é publicado em localhost:5433. POSTGRES_PASSWORD no arquivo local é um placeholder público para desenvolvimento; substitua-o em ambientes privados.

- GET /healthz confirma que o processo da API está ativo.
- GET /readyz confirma conexão com o PostgreSQL e compatibilidade com a versão de schema. O bootstrap inicializa a tabela de versões; um runner de migrations será definido em ticket próprio.
- O volume raw-storage, montado em /data/raw, reserva storage de filesystem local para o ticket de ingestão; este bootstrap ainda não grava arquivos nele.
- O serviço web encaminha /api/* para a API.

Comandos de qualidade e build:

```sh
make lint
make test
make build
make ci
make smoke
make down
```

make smoke sobe um projeto Compose isolado chamado recursos-smoke, consulta health/ready, valida o proxy da web e remove apenas os containers e volumes desse projeto. Para usar portas diferentes, passe SMOKE_API_PORT, SMOKE_WEB_PORT e SMOKE_POSTGRES_PORT; para desenvolvimento paralelo, use make dev PROJECT_NAME=recursos-outro.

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
