# 01 — Protocolo de execução agentic (1 issue = 1 PR)

## Invariantes

A issue principal é o índice de progresso; o corpo de cada sub-issue é a mini-SPEC executável. GitHub Issues/PRs/commits são o registro durável. Kanban representa o estado, não substitui as evidências. A sessão principal é o orquestrador único de seleção, locks, coordenação, escrita de estado mestre e integração; cada subagente atua somente na issue e worktree atribuídas. Usar ferramentas disponíveis do harness do projeto, Graphify primeiro e Ponytail ULTRA; não reinstalar globalmente, não alterar AGENTS.md para contornar gates, não assumir que hooks funcionam sem smoke. Nenhum agente ganha permissão de produção por ter acesso a GitHub.

## A. Seleção de lote

Entrada explícita `Quantidade de tickets: N` (inteiro positivo), `issue principal: #real`, objetivo e restrições do usuário. N=1 é execução sequencial; N>1 permite paralelo. N é limite máximo, não obrigação de preencher vaga. Sem aprovação de novo lote, não coletar trabalho adicional. A aprovação de execução não é aprovação de merge.

1. Reconciliar estado real: ler pai, filhos nativos, dependências, board, PRs abertas/mergeadas, branch padrão e últimos resultados. Se houver PR aberta ou worktree ativa, retomar a mesma em vez de duplicar. Conferir marcadores e status.
2. Elegível = sub-issue no escopo, aberta, não reservada, sem PR concorrente, todos os pré-requisitos mergeados e pós-merge verificado, base contém os merges, sem blocker de fonte/segurança; R-031 exige autorização de expansão. Um ticket Done não volta automaticamente a Ready.
3. Ordenar por P0 antes de P1, menor onda topológica, menor ID R-xxx (salvo prioridade explícita do usuário). Selecionar até N. Uma dependência não pode ser implementada no mesmo lote como se já estivesse pronta; stacked PRs não fazem parte deste fluxo.
4. Conferir fronteiras de escrita no código e declarar paths pretendidos por agente. DAG não garante ausência de conflito. Reservar locks lógicos de arquivos, migrations, contratos, CI/config compartilhada e ambientes/smokes externos. Mudança em shared registry/catalog/contracts/migration numbering precisa de único escritor ou lote serial. Se houver sobreposição, reduzir N, usar ticket de integração posterior autorizado ou serializar. Não criar novo ticket implícito. Não alterar escopo para forçar paralelismo.
5. Registrar no pai/card o lote, IDs, prioridade, agentes, locks, base SHA e estado; apresentar seleção e blockers. Se nenhum Ready, parar com motivo e próximos pré-requisitos. Não inventar progresso.

## B. Worktrees e ambientes

No checkout de controle (não usar working tree suja para integração):

```bash
git fetch origin --prune
BASE_BRANCH=master # substituir pelo valor confirmado do repositório
BASE_SHA=$(git rev-parse "origin/$BASE_BRANCH")
# exemplo; usar IDs reais e paths aprovados
 git worktree add -b feat/R-013-cgu ../recursos-wt-R-013 "$BASE_SHA"
 git worktree add -b feat/R-014-especiais ../recursos-wt-R-014 "$BASE_SHA"
 git worktree list --porcelain
```

Não usar `git checkout` global para alternar branches de agentes. Cada worktree tem seu próprio branch, `.harness`, skills locais quando necessários, caches/fixtures, banco/schema de teste, portas e compose project name exclusivos (`recursos-r013` etc.). Não compartilhar volumes de escrita, arquivos .env ou credenciais de produção. Dependências podem usar cache somente leitura e explicitamente configurado; não apontar HOME global nem symlinks conflitantes. Verificar `git status`, branch, base/head e paths antes de delegar. Sem worktree duplicada. Sem force push, sem reset destrutivo, sem apagar alterações alheias. Se worktree contém alterações, preservar e reportar; limpar somente após merge/pós-merge confirmado e checkout limpo.

## C. Execução por ticket (implementar → revisar → validar)

1. **Implementador:** ler issue integral, specs e contratos versionados, AGENTS.md e código relevante; Graphify primeiro, verificar fontes originais. Registrar plano mínimo, paths, baseline e teste de comportamento (TDD quando aplicável). Implementar apenas escopo. Atualizar checklist I01–I04 com evidências conforme completar; não mexer no pai/Done. Usar fixtures sintéticas; dados reais só em ambiente autorizado e redigido. Criar commits claros e uma Draft PR com `Refs #<filho>` e `Parent #<pai>`; não `Fixes/Closes` para evitar fechamento automático antes do pós-merge. Se não puder fazer draft, registrar e não duplicar PR.
2. **Revisor Standards:** agente independente do implementador, mesmo ticket/worktree e HEAD exato, leitura sem editar, verificar estilo, segurança, invariantes, design mínimo, regressões, licença e manutenção. Relatar achados com severidade, arquivo/linha e teste. Implementador resolve; nova revisão no HEAD novo.
3. **Revisor Spec:** agente independente verifica cada critério da mini-SPEC, limites, dependências, contratos e comportamento. Não confundir mock com fonte oficial nem inferência com dado confirmado. Pode aprovar tecnicamente ou bloquear. Em caso de dúvida sobre fonte, conferir evidência oficial.
4. **Validador/testador:** independente do implementador, na mesma worktree (sem edição simultânea; acesso coordenado) ou ambiente isolado no mesmo HEAD; executa comandos não filtrados, regressões, unit/integration/contract/E2E aplicáveis, lint/build e smoke. Se usar ambiente separado, provar checkout do mesmo SHA. UI: usar agent-browser/Playwright, comparar API e tela e capturar evidência autorizada. Não aceitar CI simulado, skip arbitrário, tests editados para mascarar falha. Se testes faltarem, voltar ao implementador.
5. Registrar no filho e no board: testes, evidências, achados/resolução, base/head, status. Atualizar PR e tornar Ready for review apenas quando pré-gates técnicos passarem; pedir aprovação explícita. Todos os comandos críticos devem produzir saída bruta; RTK e TOON não podem alterar evidência, outputs de testes nem contratos. Caveman não reduz conteúdo persistido. Não reportar porcentagem baseada em checklist parcial como conclusão.

## D. Aprovação e merge de lote

- O orquestrador apresenta tabela por issue/PR, head SHA completo, CI, review Standards/Spec, smoke, blockers e resultado observável. Aguardar aprovação explícita do usuário para cada PR e HEAD (pode aprovar lista específica no mesmo ato). Sem aprovação, permanece Awaiting approval; não fazer merge automático nem fechar issue.
- Merge **serial por PR**, mesmo que implementação tenha sido paralela. Usar merge commit (política atual do projeto; se não permitido, pedir decisão, não trocar para squash/rebase). Reconsultar branch padrão, estado da PR, head/base, checks/reviews/approval imediatamente antes de integrar. Se base avançou desde validação (inclusive por merge de outro ticket do lote), atualizar branch com merge da base, resolver conflitos pelo implementador, rodar gates de novo no novo HEAD e renovar aprovação humana. Não usar aprovação de SHA antigo. Não bypassar proteção/admin ou CI. Se merge queue for exigida, aguardar resultado confirmado e preservar a regra de SHA/evidência conforme política aprovada; se incompatível, bloquear.
- Conferir PR realmente mergeada, merge commit presente na branch padrão, e executar pós-merge sobre checkout limpo do resultado integrado. Falha pós-merge não é Done; abrir/registrar incidente e correção autorizada, manter issue aberta e dependentes bloqueados.
- Após validação positiva, preencher M01–M03, registrar recibo de merge, fechar filho, marcar seu checkbox no pai e mover card Done, verificar readback. M04 representa a transação de encerramento: assinalar ao preparar fechamento, confirmar fechamento/pai/board; se falhar, desmarcar/reconciliar e manter pendência de sincronização. Não fechar pai até todos os filhos do escopo e gates; nunca fechar por PR apenas aberta/mergeada.
- Ao terminar o lote, emitir handoff, mostrar Done, bloqueados e próximos Ready. Não despachar automaticamente próximo lote sem autorização explícita (ainda que N original seja maior que elegíveis). Se usuário autorizou execução sequencial continuada de uma lista específica, só processar os IDs autorizados e repetir gate de merge individual; nunca inferir autorização de merge.

## E. Recuperação e concorrência

Falha de agente: preservar branch/worktree/commits, marcar Blocked ou In progress com motivo e último SHA; novo agente retoma com mesmo ticket. Falha de CI/review: não fechar, retornar In progress. Conflito: travar paths compartilhados, resolver numa worktree por responsável. Falha de fonte: registrar indisponibilidade e alcance, fallback só se spec e gate permitirem; aprovação formal de exceção com lacuna registrada, não declarar fonte integrada. Falha de API GitHub: reconsultar estado antes de repetir criação/merge; nunca duplicar PR/ticket. Divergência board/pai/filho: recuperar a partir de estado real de Git e evidências; atualizar estados idempotentemente com orquestrador único. Sem subagentes/worktrees reais disponíveis, reportar limitação e executar sequencialmente somente se autorizado; não simular independência.
