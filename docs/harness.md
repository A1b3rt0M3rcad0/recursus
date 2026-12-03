# Harness de desenvolvimento — projeto local

O manifesto harness/sources.json fixa commits de origem e versões npm. O bootstrap usa uma única cópia de cada skill em .agents/skills, clones e toolchains locais em .harness. Não usa o instalador global Caveman, nem graphify install global, nem rtk init global. Os hooks próprios do projeto implementam a política sem sobrepor instaladores concorrentes. Nenhuma configuração global deve ser alterada.

## Comandos
- python3 scripts/harness.py bootstrap — obter fontes fixadas, copiar skills completas, instalar ferramentas e Chrome local; falha com código não zero se uma etapa falhar.
- python3 scripts/harness.py doctor — verificar todos os skills, revisões e CLIs.
- python3 scripts/harness.py smoke — round-trip TOON, execução RTK bruta, atualização e consulta Graphify numa fixture, navegador local com página sintética, self-test dos hooks.
- python3 scripts/harness.py run graphify query "pergunta"
- python3 scripts/harness.py run skills find "termo"
- python3 scripts/harness.py run agent-browser --help
- python3 scripts/harness.py run rtk --help
- python3 scripts/harness.py toon path.json — saída TOON só se JSON decodificado for exatamente equivalente; caso contrário retorna JSON original. Não altera o arquivo.

## Hooks Codex
SessionStart e PostCompact reforçam a política Caveman, Ponytail Ultra, Graphify e TOON. PreToolUse aciona RTK nativo exclusivamente para comandos exatos de leitura de visão geral; para todo o restante, não intercepta. TOON não substitui automaticamente o resultado de tools: o hook de sessão habilita a política e o wrapper explícito executa a conversão reversível. Outros clientes que leem AGENTS.md e .agents/skills podem executar os mesmos comandos; hooks específicos desses clientes não estão configurados.

Revisar .codex/hooks.json e autorizar hooks pelo mecanismo nativo do Codex. Não desativar sandbox, não alterar aprovações nem instalar hooks globais. Se o host não suportar os eventos, AGENTS.md continua sendo a política, não garantia técnica de execução.

## Instalação e atualização
Dependências transitivas do npm e Python são resolvidas na primeira instalação; npm gera lock local. Para atualização intencional revisar os commits e licenças upstream, alterar manifesto, executar bootstrap e smoke. Clones são verificados por SHA; cópias de skills existentes divergentes causam erro em vez de sobrescrita. Remover ou mover manualmente apenas a cópia local divergente após revisão. Não executar código não revisado nem enviar dados confidenciais a ferramentas externas.

Validação remota inicial: fontes e paths consultados via GitHub; ambiente de autoria sem DNS para GitHub, sem instalação executada. O smoke é obrigatório em checkout com rede antes de considerar o harness operacional. Não confundir existência de configuração com funcionamento comprovado.
