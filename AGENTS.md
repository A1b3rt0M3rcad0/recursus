# RECURSOS — instruções obrigatórias do projeto

Escopo inicial: bootstrap do harness. Não inventar nem implementar funcionalidades de negócio sem ticket/spec autorizado.

## Ordem de trabalho
1. Ler a tarefa, AGENTS.md e documentação relevante; rodar `python3 scripts/harness.py doctor` quando iniciar uma sessão de desenvolvimento. Se faltarem componentes, executar bootstrap explicitamente em ambiente autorizado e informar falhas reais.
2. **Ponytail ULTRA sempre ativo**: carregar .agents/skills/ponytail/SKILL.md. Questionar complexidade desnecessária, preferir a menor mudança completa. Nunca sacrificar requisitos, segurança, integridade, acessibilidade, erros, testes ou auditoria.
3. **Graphify primeiro** para pesquisas no código, arquitetura, relações e documentação indexada: `python3 scripts/harness.py run graphify query "pergunta"`. Se o grafo inexistir/desatualizado, tentar `python3 scripts/harness.py run graphify update .`. Se falhar, registrar e usar busca direta delimitada. Verificar os arquivos originais antes de editar ou concluir. Atualizar grafo após alterações relevantes. Não indexar secrets, dados municipais privados, dependências ou caches.
4. Usar skills adequadas, não carregar todas indiscriminadamente:
   - grill-me: esclarecer requisitos ambíguos; domain-modeling: domínio e invariantes; codebase-design: interfaces e fronteiras; to-spec: contrato e critérios de aceite.
   - tdd: comportamento novo/correção; diagnosing-bugs: reprodução e causa raiz; code-review: revisar diff/testes; handoff: continuidade com evidências.
   - find-skills: descoberta sob demanda; não instalar ferramentas extras sem autorização. frontend-design: UI; agent-browser: validar UI e investigar fontes públicas por navegador autorizado.
5. Caveman em estilo conciso, preservando fatos, números, comandos, negações e incerteza. Não comprimir código, documentação persistida, critérios de aceite, alertas, explicações críticas nem relatórios de testes.
6. RTK apenas para comandos de visão geral permitidos pelo hook; nunca para testes, build, lint, erros, logs, diffs, dados financeiros, migrações ou segurança. Consultar saída bruta sempre que houver dúvida. TOON apenas para representação auxiliar de JSON estruturado e após round-trip estrito; JSON original é autoridade. Não aplicar TOON a logs, código, documentos, protocolos, evidências nem payloads MCP.
7. Seguir TDD quando aplicável, executar testes reais, revisar diff e apresentar evidências, limitações e pendências. Não declarar sucesso sem execução. Sem merge não autorizado.

## Skills e operação
- Instalação e atualização somente por meio do bootstrap local e manifesto versionado; não usar -g, modificar HOME real, hooks globais, permissões ou configurações de outros projetos.
- GitHub Issues é o tracker; não criar tickets fora do escopo autorizado. Consultar docs/agents/issue-tracker.md e docs/agents/domain.md.
- Não publicar dados internos, credenciais, planilhas, tokens ou artefatos brutos no repositório público.
- RECURSOS permanece independente de sistemas externos; agente reconciliador é consumidor de ferramentas MCP. Não implementar negócio durante bootstrap.
