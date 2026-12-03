# 02 — Kanban de engenharia

Usar um GitHub Project v2 ligado a `A1b3rt0M3rcad0/recursos`, com um card por sub-issue. Se houver Kanban externo já adotado, usar apenas uma fonte operacional primária e sincronizar identificadores explicitamente; não criar segundo board por padrão. O Project ainda não foi criado por este pacote. A issue principal pode ser um item informativo separado das 31 linhas de progresso.

## Status (fluxo obrigatório)

| Estado | Condição de entrada | Próxima transição permitida |
|---|---|---|
| Blocked | pré-requisito aberto, blocker ou falta de autorização | Ready após verificar dependências e remover blocker |
| Ready | todos os pré-requisitos pós-merge e escopo autorizado | In progress após reserva/worktree |
| In progress | implementador ativo | Review & validation ou Blocked |
| Review & validation | Draft PR + head e evidências de implementação | Awaiting approval se gates verdes; In progress se falha |
| Awaiting approval | revisão independente, smoke e CI concluídos no head atual | Ready to merge só com autorização explícita; In progress se head/base mudar |
| Ready to merge | autorização vinculada ao HEAD e base válida | Post-merge validation após merge real; voltar à revisão se stale |
| Post-merge validation | merge SHA verificado na branch padrão | Done após pós-merge e sincronização; Blocked se falha |
| Done | pós-merge aprovado + filho fechado + checklist pai marcado | não reabrir automaticamente |

## Campos

| Campo | Tipo/registro |
|---|---|
| Status | single select com valores acima |
| Ticket key | texto R-xxx estável, não confundir com issue number |
| Priority | P0 MVP / P1 expansão |
| Wave | número calculado pelo DAG |
| Phase | MVP / Expansion |
| Depends on | relações nativas + texto/links na issue |
| Batch | texto ID de lote, ex. `B-001` |
| Assignee | usuário responsável, se atribuível; identidade de subagente no card/comentário |
| Worktree / Branch | caminhos relativos/branch; não publicar caminho com dados pessoais |
| Base / Head SHA | texto, SHA completo |
| PR | relação/link de PR única |
| Tests / CI / Review / Smoke | status + link para evidência sanitizada no filho/PR |
| Approval | usuário, data, SHA autorizado; aprovação humana registrada |
| Merge SHA | SHA do commit de integração |
| Blocker | razão, evidência, próxima ação |

Não inventar campos nativos do GitHub. Se texto/relacionamento não suportado como custom field, manter valor em seção estruturada da issue/comentário e view correspondente. Não atribuir conta GitHub fictícia a subagente. Criar view Board por Status, Table por Wave/Priority, filtro Blocked e filtro Awaiting approval. Não fazer Done por automação padrão de fechamento se isso pular o pós-merge; verificar automações existentes e desabilitar apenas as conflitantes no projeto autorizado.

## Registro e sincronização

- O orquestrador atualiza Kanban nos checkpoints: seleção, worktree, Draft PR, testes, reviews, aprovação, merge e pós-merge. Implementador registra progresso e checklist do filho; agentes devolvem handoff. Um escritor por item/estado; não sobrescrever corpo editado por outra pessoa.
- Progresso mestre = filhos Done verificados / 31 (MVP em separado / 30). Usar campos e relações reais, não somente label ou PR merged. Reconciliar se checklist pai, card e estado do filho divergirem. Dependências só desbloqueiam quando merge + pós-merge aprovados e fechamento registrado. O pai lista cada ticket, não substitui o board.
- `execution/backlog.json` contém os IDs, dependências, waves, prioridade e fronteiras indicativas; os números GitHub e board reais são preenchidos no setup. O índice offline `kanban-inicial.csv` é referência, não importação que crie cards duplicados.
