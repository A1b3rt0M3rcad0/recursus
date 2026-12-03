# RECURSOS

Plataforma de dados e inteligência sobre recursos públicos. Este commit inicial configura exclusivamente o harness de desenvolvimento; não implementa funcionalidades da aplicação.

## Inicialização local

Pré-requisitos: Git, Python 3.11.5–3.14 com venv, Node.js 24+ com npm, Rust/Cargo 1.91+ já instalados; Linux, macOS ou WSL (Windows). Rede para GitHub, npm, PyPI e crates.io. Bibliotecas de sistema para Chrome devem existir previamente. O bootstrap não instala dependências do sistema.

```sh
python3 scripts/harness.py bootstrap
python3 scripts/harness.py doctor
python3 scripts/harness.py smoke
```

As dependências e os clones fixados ficam em .harness/; skills ficam em .agents/skills/. Não use instaladores globais. Leia AGENTS.md e docs/harness.md. No Codex, revise e confie nos hooks locais pelo mecanismo nativo (/hooks, quando disponível).

O bootstrap é explícito (sem downloads automáticos a cada sessão). Use o comando local run para executar ferramentas; o doctor não instala nada. A licença do RECURSOS é source-available, exclusivamente não comercial; dependências e dados externos mantêm suas licenças próprias.
