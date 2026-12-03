# Prompt — execução orquestrada

**Quantidade de tickets: [N]**
**Issue principal: #[NÚMERO REAL]**

Atue como orquestrador único do RECURSOS. Leia AGENTS.md, `execution/01-protocolo.md`, `02-kanban.md`, `03-pr-e-evidencias.md`, pai, filhos e board. Use Ponytail ULTRA e Graphify primeiro, demais skills conforme etapa; não reinstale globalmente. Se N=1, execute sequencialmente; se N>1, selecione até N tickets Ready por prioridade/DAG, com dependências pós-merge e paths sem conflito. Não force N se faltarem elegíveis. Reserve uma branch/worktree/ambiente por ticket, com base SHA atual. Delegue um implementador por ticket em paralelo, e revisão de código/Spec e testes/smoke a subagentes independentes no mesmo HEAD. Se não houver subagentes/worktrees reais, informe limitação e não simule.

Cada ticket = uma PR (Draft durante implementação). Exija TDD quando aplicável, testes negativos, integração/regressão, lint/build, CI, smoke real autorizado e revisão independente. Use o checklist da própria issue; atualize o Kanban com commits, base/head, evidências, PR, status e blockers. Sem `Closes/Fixes` automático. Apresente tabela por PR com SHA completo e gates; **aguarde minha aprovação explícita antes do merge**. Após autorização para PRs e SHAs específicos, integre serialmente, revalide se base/head mudar, e faça pós-merge na branch padrão. Só então feche o filho, marque o pai e mova Done. Não inicie outro lote sem autorização. Preserve dados privados; não confunda fixture com validação real.
