# Contrato de resolução de identidade (R-012)

Este contrato implementa os requisitos de `specs/05-dominio.md` e `specs/06-qualidade-e-metricas.md`. A migration 9 é a DDL de produção; `contracts/schema-reference.sql` é somente uma referência.

## Identidade e candidatos

- A versão atual persiste grupos para `public_entity`, `author`, `amendment`, `allocation`, `instrument` e `financial_event`. Relações, documentos e objetos sem tabela canônica própria não podem ser enviados à resolução de identidade.
- Uma chave é comparada dentro de seu namespace. Emendas também exigem jurisdição e exercício completos e compatíveis, independentemente da ordem dos argumentos. CNPJ numérico só é evidência exata quando os dígitos verificadores são válidos; valores contraditórios de jurisdição/exercício mantêm registros separados.
- Namespace diferente com chave parecida, ou objeto normalizado semelhante, produz somente candidato. A pontuação Jaccard de tokens dobrados para acentos serve para triagem; não aprova fusão.
- A aprovação de um par com identificadores em namespaces diferentes requer um `identity_alias` cuja observação pública confirme namespace, chave e jurisdição/exercício. O trigger de banco repete essa validação. Merge/split exigem observação pública que corresponda a um dos identificadores envolvidos e registram request ID, autor, razão, evidência e grupos antes/depois.
- Candidatos e decisões são append-only. Uma fusão aceita o candidato correspondente; rejeição grava decisão versionada e justificada. Um split restaura grupos ativos sem apagar eventos ou assertions.

## Assertions, retificações e precedência

- Cada assertion preserva a chave de registro da fonte, a observação pública, valor JSON, campo e instante observado. Origem, chave e instante precisam corresponder à observação; campo/valor precisam ser iguais ao campo mapeado em `observation.fields`.
- Uma retificação referencia uma assertion anterior do mesmo registro, entidade e campo, na mesma fonte, e precisa ser posterior. O banco impede que uma assertion seja retificada por duas linhas concorrentes.
- Policies são imutáveis após a primeira seleção da versão. Regras adicionais só podem compor a versão mais recente antes de seu primeiro uso, e intervalos de uma fonte na mesma versão não podem se sobrepor. Seleções são imutáveis, versionadas por entidade/campo e armazenam `as_of`, policy, assertion escolhida, justificativa e ator. A API revalida a escolha sob lock no banco antes de gravá-la; assertions observadas após `as_of` não participam.
- Valores JSON `null` não são escolhíveis. Empate entre fontes com valores divergentes retorna conflito; override exige justificativa. Ambas as assertions continuam preservadas.
- `identity_current_conflict` mostra apenas pares ainda atuais dentro de um grupo ativo. `identity_assertion_conflict` mantém o histórico; um split pode retirar o conflito da visão atual sem apagar sua evidência.

## API e autorização

Todas as rotas passam por OIDC e emitem evento de auditoria:

| Rota | Ação | Permissão |
|---|---|---|
| `POST /v1/identity/candidates/compare` | Comparar e abrir candidato quando houver sinal | `reconciliation:propose` com papel `analyst`/`platform_admin` no tenant, ou administrador de plataforma |
| `POST /v1/identity/candidates/{id}/reject` | Rejeitar candidato com razão | Usuário `platform_admin` com `reconciliation:approve` |
| `POST /v1/identity/aliases` | Registrar alias comprovado | Usuário `platform_admin` com `reconciliation:approve` |
| `POST /v1/identity/assertions` | Registrar assertion pública respaldada pela observação | Usuário `platform_admin` com `source:sync`; operador tenant não pode escrever fatos globais |
| `POST /v1/identity/precedence` | Publicar regra imutável | Usuário `platform_admin` com `reconciliation:approve` |
| `POST /v1/identity/selections` | Selecionar valor para campo/instante | Usuário `platform_admin` com `reconciliation:approve` |
| `POST /v1/identity/merges` | Fundir grupos comprovados | Usuário `platform_admin` com `reconciliation:approve` |
| `POST /v1/identity/splits` | Separar registro com evidência | Usuário `platform_admin` com `reconciliation:approve` |

Decisão, seleção, merge e split exigem `Idempotency-Key`; a mesma chave e o mesmo comando repetem o resultado, enquanto reutilizar a chave com comando diferente conflita. Erros não retornam SQL nem mensagem interna.
