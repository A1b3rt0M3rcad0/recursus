# 01 — Produto e limites

## Objetivos
- Responder quanto foi destinado, recebido, executado e permanece pendente, com denominadores e cobertura explícitos.
- Descobrir emendas por autor, município, exercício, secretaria, beneficiário, objeto e modalidade; pesquisar instrumentos, parcelas, documentos de despesa e evidências.
- Visualizar o percurso de cada recurso; detectar dados conflitantes, duplicados, ausentes ou desatualizados.
- Possibilitar agentes externos consultarem, registrarem vínculos e reconciliações de forma auditável.
- Permitir integrar quaisquer sistemas de projetos por referência externa, sem reimplementar seu domínio.

## Escopo territorial e temporal
| Dimensão | Granularidade |
|---|---|
| Federação | Brasil, UF IBGE (2 dígitos), município IBGE (7 dígitos) |
| Destinação territorial | município beneficiário, sede da entidade, local da execução, abrangência múltipla/indefinida (distintos) |
| Governo de origem | União, estado/DF, município autor; não confundir com destino |
| Entidade | CNPJ quando divulgado, órgão, unidade orçamentária, fundo, entidade privada |
| Temporal | exercício LOA, ano da emenda, exercício da execução, data do evento, data de publicação, data observada |
| Orçamentária | função/subfunção, programa, ação, natureza da despesa, fonte/destinação e modalidade quando disponíveis |
| Financeira | emenda, destinação, instrumento, parcela, documento, evento, alocação a projeto |
| Objeto | texto original, texto normalizado, tema, rua/trecho/bairro quando comprovado |

Piloto: Imbituba, código 4207304, SC, exercícios 2024–2026; backfill adicional de instrumentos ainda vigentes mesmo se anteriores. Cobertura federal extensível nacionalmente; estadual inicialmente SC; municipal por adapter de cada ERP/portal ou importação autorizada. Não representar cobertura inexistente como zero.

## Usuários e jornadas
Gestor municipal: filtra emendas, abre detalhe e acompanha pendências. Convênios: compara registros internos com oficiais e anexa evidências. Financeiro: confere repasses e despesas, sem confundir valores planejados com pagos. Auditor: consulta histórico e trilha. Agente externo: pesquisa, investiga, cria proposta, registra decisão e verifica sincronização. Administrador: habilita fontes, escopos, acesso e agenda de ingestão.

## Fora de escopo inicial
ERP contábil, execução de pagamentos, cadastro de emendas em portais governamentais, emissão de atos oficiais, gestão de cronograma de obras, motor próprio de agentes, promessa de captação de verba. Transferências constitucionais gerais (FPM/Fundeb etc.) podem virar módulos posteriores, não somar ao universo de emendas. PNCP e Siconfi são complementos, não prova automática de uso de emenda.

## Critérios de resultado
MVP deve cobrir ao menos uma fonte federal estruturada, uma fonte estadual/controle e uma municipal oficial ou importação auditável, além de Convênios; registrar anos e campos disponíveis por fonte. Busca e detalhe acessíveis em REST/MCP/dashboard; reprocessamento idempotente, rastreio até registro original; caso real de conciliação com CONGRES concluído em ambiente autorizado, incluindo validação humana e readback. Meta de cobertura piloto: reconciliar 100% das linhas elegíveis da planilha por classificação (confirmada, candidata, sem correspondência, conflito), sem exigir que todas tenham vínculo confirmado.
