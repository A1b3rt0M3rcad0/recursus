# 05 — Domínio, granularidade e persistência

## Entidades e chaves
| Entidade | Grão / identidade | Campos centrais |
|---|---|---|
| Municipality | IBGE 7 dígitos | UF, nome, aliases |
| Government / PublicEntity | esfera + identificador oficial, CNPJ quando aplicável | órgão, poder, unidade, nome, vigência |
| Author | jurisdição + autoridade/ID oficial + mandato (relação) | tipo pessoa/bancada/comissão, nome, partido no período, aliases |
| Amendment | jurisdição de origem + exercício + código oficial com namespace; identidade provisória se sem código | tipo/modalidade, LOA, autor(es), objeto original, status, valor autorizado |
| Allocation | destinação individual identificada na fonte | emenda, beneficiário, território (papel), objeto, valor destinado, classificação orçamentária |
| Instrument | sistema emissor + código (proposta distinta de instrumento) | modalidade, concedente, convenente, vigência, valor global, repasse previsto, contrapartida documentada |
| InstrumentFunding | relação N:N destinação/instrumento | valor atribuído, evidência, status |
| Transfer | parcela/ordem de repasse identificada | emissor, recebedor, instrumento/destinação, data, valor, estágio e reversão |
| FinancialEvent | documento+item+estágio+entidade+exercício em namespace oficial | empenho/liquidação/pagamento/receita/estorno, data, valor, vínculo e fase (origem/local) |
| FinancialAttribution | relação evento/alocação | valor atribuído, método, evidência; total não excede evento líquido salvo revisão explícita |
| Accountability | instrumento + ciclo | prazo, entrega, status, documento |
| Document | origem + ID oficial ou hash | título, tipo, URL, edição, página, visibilidade |
| Source / Dataset / SyncRun / RawArtifact / Observation | fonte e partição; observação imutável por chave + hash | origem, datas, payload, schema/parser, status, localização, cobertura |
| Assertion / CanonicalRevision | entidade/campo/fonte/observação; revisão | valor bruto/canônico, precisão, período, fonte, autoridade, seleção, razão |
| ExternalReference / FundingProjectLink | tenant + sistema + tipo + ID externo; vínculo com alocação | hash do snapshot observado, valor atribuído, evidência, status e versão |
| Reconciliation / Evidence / Proposal / Decision / Divergence | processo, item, decisão/version | candidato, fatos, conflitos, proposta, aprovação humana, resultado e readback |
| Tenant / Membership / AuditEvent | organização/usuário/ação | escopos, actor, timestamp, diff, request/trace |

Usar UUID interno estável, chaves externas como strings. Chave nacional de emenda não é somente número; códigos municipais repetem por exercício e jurisdição. Dado sem identificador único fica em staging/candidato com ID provisório, não fundir por nome. `budget_year`, `execution_year`, `effective_at`, `published_at`, `observed_at` independentes; data sem precisão diária usa precisão declarada (ano/mês/dia). Fonte pública global; informação interna, links e decisões isoladas por tenant. `null` significa desconhecido; usar status de completude separado.

## Status ortogonais
- Emenda: proposed, authorized, blocked, cancelled, unknown (mapeamento por fonte, preservar raw; não confundir com realização).
- Instrumento: proposed, signed, active, expired, closed, cancelled, unknown; vigência calculada não prova encerramento.
- Financeiro: planned, committed, liquidated, paid, received, reversed, unknown; estágios não mutuamente exclusivos para um conjunto de parcelas.
- Execução física: not_started, in_progress, completed, interrupted, unknown; só via evidência de obra/projeto.
- Conciliação: candidate, investigating, proposed, approved, rejected, applied, verified, failed, stale; sem correspondência é outcome explícito, não conclusão universal.

Uma conciliação guarda evidência imutável, proposta ligada à versão das evidências e ao hash do snapshot, decisões humanas também vinculadas a esse hash e eventos append-only. Evidência nova invalida uma aprovação. O snapshot externo é compartilhado por todas as conciliações da referência; quando seu hash muda, aprovações e propostas anteriores são invalidadas e cada conciliação volta à investigação, exigindo evidência e aprovação novas. Uma referência só pode ter um vínculo pendente por vez. Enquanto a ação externa estiver em andamento, o snapshot e a conciliação correspondente não podem ser alterados ou revogados. A alocação mantém uma reserva global para vínculos pendentes, aplicados ou verificados, inclusive entre tenants; a soma nunca passa do valor alocado conhecido, e uma redução abaixo dessa reserva é recusada. Falha confirmada sem efeito e reversão confirmada liberam a reserva. Se houve efeito externo, só a confirmação de reversão por readback `0.00` libera a reserva. O RECURSOS não executa mutações no sistema externo.

## Integridade e queries
Montantes `NUMERIC(20,2)`; transporte string decimal; moedas não BRL segregadas ou rejeitadas. Estornos são eventos com referência ao original, valor positivo e sinal derivado. Revisão não cria evento adicional. Índices por município/exercício/esfera, código, CNPJ, autor, updated_at, GIN full text/trigram do objeto e par tenant/sistema. Materialized views ou projeções incrementais por (município, exercício, esfera, fase, modalidade, cobertura); refresh atômico/versionado. Keyset pagination por `(sort_key,id)`; nenhuma contagem infinita em requisição. Não usar `float` para dinheiro.

## Exemplo de relações
Emenda A 500 mil possui destinações de 300 mil e 200 mil. Emenda B 300 mil possui destinações de 250 mil e 50 mil. A destinação A1 e B1 financiam projeto X (550 mil); A2 e B2 financiam Y (250 mil). Valor da emenda não é replicado em todos os projetos. Emenda, instrumento, transferência e despesa são eventos/entidades diferentes no mesmo ciclo financeiro, não componentes aditivos do total de recursos.
