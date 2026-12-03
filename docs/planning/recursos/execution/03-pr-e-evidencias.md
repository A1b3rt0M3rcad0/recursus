# 03 — Pull requests, Quality Gate e recibo de execução

## Uma PR por SPEC

A PR de implementação deve corresponder a um único filho R-xxx, nunca agrupar tickets. O setup documental anterior é exceção explícita fora do backlog. Crie Draft PR cedo com título `[R-xxx] ...`, corpo de `templates/pr.md`, `Refs #child` e `Parent #parent`. Não usar closing keywords: `Closes`/`Fixes` fecham automaticamente no merge antes do nosso pós-merge. Não inserir `Closes #pai`. Preencher links reais, branch padrão detectada, base SHA e head SHA. Se ferramenta não conseguir criar Draft, documentar; não criar PR substituta duplicada.

## Quality Gate antes do merge

| Gate | Evidência obrigatória |
|---|---|
| Escopo | issue e checklist I01–I04, diff dentro dos paths reservados, spec/contrato versionado |
| Testes | comandos completos, status de saída, ambiente, contagem/resultado, casos negativos; N/A justificado |
| Lint/build | comandos reais aplicáveis ao código existente; sem reduzir checks para verde |
| Regressão/segurança | fluxos tocados, isolamento, segredos, migrations, contratos financeiros/API/MCP |
| Smoke | resultado observável por ticket e SHA; real autorizado quando exigido, fixture identificada como fixture |
| Review Standards | agente independente, achados e resolução, HEAD atual |
| Review Spec | agente independente, critérios e escopo, HEAD atual |
| CI | checks exigidos pelo branch protection e workflow real do projeto, link/run IDs, HEAD atual |
| Aprovação | autorização humana explícita vinculada à PR e HEAD SHA completo |

R-001 deve criar/validar CI da aplicação, distinto do workflow do harness; não presumir nome de job existente. R-001 requer ambiente reproduzível; se ainda inexistente, testar somente o que realmente foi criado. Fontes: prova de URL, recorte, timestamp, status, checksum/amostra sanitizada, cobertura; não afirmar sucesso de live sem execução. Para UI, evidência de navegador e verificação de valores/estados; para dados financeiros, validar precisão, não duplicidade e proveniência; para MCP, handshake e tools/list/call reais em ambiente de teste; para CONGRES, dry-run e autorização separada para mutação de dados reais.

## Merge e pós-merge

Exemplo, somente após aprovação e gates:

```bash
REPO=A1b3rt0M3rcad0/recursos
# preencher PR e HEAD_SHA reais, verificar a branch padrão previamente
 gh pr view "$PR" --repo "$REPO" --json state,headRefOid,baseRefName,mergeStateStatus,reviewDecision,statusCheckRollup
 gh pr checks "$PR" --repo "$REPO"
 gh pr merge "$PR" --repo "$REPO" --merge --match-head-commit "$HEAD_SHA"
 gh pr view "$PR" --repo "$REPO" --json state,mergedAt,mergeCommit,url
 git fetch origin --prune
 git merge-base --is-ancestor "$MERGE_SHA" "origin/$BASE_BRANCH"
```

Não use `--admin`, auto-merge, force ou merge de PR cuja base/head mudou. A aprovação humana é condição adicional aos reviews de agentes/branch protection. Se o repositório exigir revisores humanos distintos, cumprir política. Não simular `Local CI approval` nem assinar em nome de outra pessoa. Autor da decisão = usuário autenticado que aprovou, mensagem/link e SHA. Após merge serial, validação do resultado integrado na branch padrão em worktree limpa (suite afetada e smoke). Se falhar, registrar incidente e manter filho aberto, não fazer rollback não autorizado. Somente após resultado positivo sincronizar filho, pai e Kanban com readback. Relatório final do lote enumera PR, merge SHA, verificações, blockers e próxima lista Ready.

## Recibo e persistência

Anexar ao filho/PR (comentário ou artefato privado autorizado, nunca segredo) a versão da spec, base/head, comandos e resultados, logs redigidos, ambiente, horário, links CI, IDs de review, evidência smoke, aprovação e merge SHA/pós-merge. Mudança de código invalida evidência de HEAD anterior. Não publicar planilha privada, CPF, contas bancárias, tokens, payloads reais internos ou screenshots com dados protegidos. Não reduzir logs de testes com RTK, TOON ou Caveman; conservar artefatos originais em storage apropriado. Use `templates/status.md` e `templates/handoff.md`.
