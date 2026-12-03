# Verificação do pacote

- 31 issues com dependências existentes e topologicamente ordenadas.
- 33 contratos de entrada MCP com JSON Schema válido.
- 17 fontes catalogadas.
- JSONs parseados e schema canônico validado estruturalmente.
- DDL e OpenAPI são drafts de referência; não executados contra PostgreSQL nem testados por servidor real. Nenhum adapter implementado.
- Fixtures sintéticas; não são resultados de coleta.

## Validação adicional v2 — protocolo de execução
- 31 mini-SPECs preservadas e ampliadas, 527 checkboxes de execução/aceite no total.
- 63 dependências diretas, DAG acíclico/topologicamente válido, 14 ondas, 30 tickets MVP e 1 de expansão.
- Template da issue-mãe com 31 marcadores únicos; renderer offline testado com IDs sintéticos e com prevenção de sobrescrita; 32 corpos gerados.
- Índice Kanban com 31 linhas; specs, contratos e fixtures originais conferidos byte a byte contra o ZIP v1.
- Documentação GitHub de sub-issues, dependências e comandos CLI consultada.
- Nenhuma issue, PR ou Project foi criado/remoto alterado; números, IDs, permissões, CI, configuração efetiva do board e execução de subagentes exigem setup real. O renderer não tem funções de escrita remota.
