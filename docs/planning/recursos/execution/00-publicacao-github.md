# 00 — Cadastro do programa no GitHub (sem iniciar implementação)

**Destino exclusivo:** `A1b3rt0M3rcad0/recursos`. O repositório já recebeu LICENSE, AGENTS.md, manifesto de skills, scripts/harness.py, hooks e workflow de validação. Não substituir nem reinstalar globalmente. O plano foi atualizado offline, não criou issues. A branch padrão era `master` na última consulta; consultar novamente antes de executar.

## Pré-requisitos e publicação de specs

1. Confirmar autorização para publicar backlog, acesso ao repositório, branch padrão, escopo de escrita Issues/Projects e política de merge. `gh auth status`; `gh repo view A1b3rt0M3rcad0/recursos --json nameWithOwner,defaultBranchRef,hasIssuesEnabled` (ou operações equivalentes do conector). Não mudar regras globais/conta. Se não tiver permissão de Projects, não declarar Kanban configurado.
2. Ler `AGENTS.md`, verificar harness com `python3 scripts/harness.py doctor` e `smoke` quando instalado; registrar estado real. Não bloquear a simples publicação de specs por falta de runtime, mas R-001 não pode ser homologada sem validação aplicável.
3. Extrair o ZIP em diretório de trabalho; rodar `python3 execution/scripts/render_backlog.py --validate`. Conferir manifesto. Publicar o pacote de planejamento no repositório em `docs/planning/recursos/` por uma PR de documentação, distinta das 31 PRs de implementação; só fazer merge após autorização. Registrar SHA da versão do plano. Não copiar fixtures reais/planilhas/dados operacionais, segredos ou artefatos privados. Preservar arquivos de bootstrap anteriores. O conteúdo das issues deve apontar para essa baseline imutável.
4. Não criar tickets de outra iniciativa; não iniciar implementação durante o cadastro. Caso uma issue principal RECURSOS já exista, reconciliar por marcador/ID e confirmar a revisão do escopo, sem criar outra nem sobrescrever checklists já preenchidos.

## Ordem de cadastro e readback

O orquestrador é único escritor do cadastro. O arquivo `execution/backlog.json` é o DAG de referência; `issues/INDEX.csv` preserva a ordem lógica. Guarde mapa local `issue-map.json` (números e IDs de banco do GitHub, não segredos). O arquivo de exemplo usa placeholders, não números reais.

- Criar exatamente uma issue principal com `execution/templates/issue-principal.md`, marcador `<!-- recursos-epic:RECURSOS-EPIC-v2 -->`. Enquanto os filhos não existirem, preencher checklist com IDs lógicos; não usar números fictícios.
- Para cada R-001–R-031, buscar em **todos os estados** pelo marcador `<!-- recursos-ticket:R-xxx -->`, ler corpo e parent. Se existir uma correspondência única, reutilizar. Se houver duas ou parent divergente, interromper e reconciliar manualmente. Não reabrir/alterar status concluído por rotina. Criar as faltantes com título `[R-xxx] Título`, corpo integral da mini-SPEC e referências da baseline. Após cada chamada, persistir o número público e o `id` numérico REST retornados, além do URL. Em caso de timeout de criação, buscar o marcador antes de repetir.
- Vincular cada filho à issue principal usando **sub-issues nativas**. A lista Markdown é acompanhamento humano, não substitui relação nativa. Resolver dependências por números reais e cadastrar relação nativa `blocked by` para cada aresta do DAG (dependente → pré-requisito). Nunca inverter. Não vincular filhos de outros repositórios. Antes de POST, listar relações existentes e só criar ausentes. Se API indisponível, registrar bloqueio; checklist textual provisório não é equivalência nativa.
- Atualizar a issue principal com links `#número` reais, checklists por onda, gate e link do board. Atualizar corpos dos filhos novos com `Parent: #número`, links de deps e links permanentes das specs. Usar render offline e revisar antes de qualquer atualização. Em retomada, editar só seções de referência/controladas, preservar checklists e conteúdo manual; não re-renderizar issue existente sobre trabalho em andamento.
- Criar/reutilizar **um** GitHub Project v2 `RECURSOS — Implementação`, conectar repositório, configurar campos conforme `02-kanban.md` e cadastrar cada filho uma vez. Issue-mãe é o índice (pode ficar no board como epic, excluída das views de tickets). Inicialmente R-001 Ready se baseline e pré-condições verificadas; demais Blocked. Labels de propósito/fase/prioridade, milestone `RECURSOS MVP` (R-001–030) e `RECURSOS Expansão` (R-031). Não aplicar label de Ready se dependências abertas.
- Readback: 1 pai, 31 filhos únicos, 31 cards únicos (excluindo pai), todos os vínculos e arestas esperados, nenhuma dependência invertida, checklist 0/31 para novos tickets, fases e status coerentes. Se houver execução anterior, reconstruir progresso pelos merges/pós-merge comprovados, jamais resetar para 0. Guardar mapa final com URLs reais e publicar comentário sanitizado de setup. Encerrar cadastro e não disparar lote automaticamente.

## Renderização offline

```bash
python3 execution/scripts/render_backlog.py --validate
python3 execution/scripts/render_backlog.py --render /tmp/recursos-issues-iniciais
# Depois de confirmar os IDs reais e preencher issue-map.json (modelo em templates/):
python3 execution/scripts/render_backlog.py --mapping /caminho/issue-map.json --render /tmp/recursos-issues-vinculadas
```

O renderer não cria/edita issues nem chama GitHub. Saídas iniciais têm referências lógicas; saídas com mapa parcial ainda podem conter referências não resolvidas. Antes de concluir setup, exigir mapa completo dos 31 filhos, SHA real, board real e links conferidos. Nunca aplicar corpos novos sobre checklists ativos.

## Comandos/API de referência (executar apenas após autorização)

```bash
REPO=A1b3rt0M3rcad0/recursos
# renderizar corpo novo com marcador, baseline e dependências lógicas
# usar arquivo revisado, não passar tokens em argumentos
 gh issue create --repo "$REPO" --title "[R-001] Bootstrap do repositório e CI" --body-file /caminho/issue.md
 gh api "repos/$REPO/issues/$CHILD_NUMBER" --jq '{number,id,html_url,state}'
 # vínculo pai-filho: sub_issue_id é ID REST do filho, NÃO issue number
 gh api --method POST "repos/$REPO/issues/$PARENT_NUMBER/sub_issues" -F sub_issue_id="$CHILD_DB_ID"
 # bloqueio do filho: issue_id é ID REST do pré-requisito
 gh api --method POST "repos/$REPO/issues/$CHILD_NUMBER/dependencies/blocked_by" -F issue_id="$DEP_DB_ID"
 gh api --paginate "repos/$REPO/issues/$PARENT_NUMBER/sub_issues"
 gh api --paginate "repos/$REPO/issues/$CHILD_NUMBER/dependencies/blocked_by"
 # usar somente depois de identificar o projeto, owner e number reais
 gh project item-add "$PROJECT_NUMBER" --owner "$PROJECT_OWNER" --url "$CHILD_URL"
```

A versão atual do `gh issue create` também documenta `--parent`, mas não usar junto com o POST sem readback. Project v2 requer escopos/permissões apropriados; use UI/GraphQL/CLI compatível. O setup não depende da alteração global de `gh` nem instala ferramentas globais. Se a API/CLI não suportar um recurso, usar interface oficial autorizada e verificar, ou reportar pendência.

Referências oficiais verificadas em 03/12/2026:
- https://docs.github.com/en/rest/issues/sub-issues
- https://docs.github.com/en/rest/issues/issue-dependencies
- https://cli.github.com/manual/gh_issue_create
- https://cli.github.com/manual/gh_project_item-add
- https://cli.github.com/manual/gh_pr_merge

## Resultado esperado do agente de cadastro

Entregar link da issue-mãe, 31 números reais mapeados por R-xxx, link do Project, número de relações verificadas, baseline SHA, blockers e primeira lista de Ready. Não iniciar código, não criar PRs de implementação, não inventar IDs. O usuário decide N para o primeiro lote.
