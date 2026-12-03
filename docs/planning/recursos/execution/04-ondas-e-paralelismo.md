# 04 — Ondas e execução paralela

Ondas abaixo são níveis topológicos mínimos, **não** lotes automaticamente autorizados. Um ticket de onda posterior pode estar Ready enquanto outro independente de onda anterior permanece aberto, desde que seus próprios pré-requisitos estejam concluídos e paths/ambientes não conflitem. A ordem de seleção preferencial continua P0, onda, ID. O limite N informado pelo usuário é máximo, não meta de ocupação. O plano contém 31 filhos e 63 relações de dependência direta; não cadastrar dependências transitivas redundantes.

| Onda | Tickets | Paralelismo teórico máximo dentro da onda |
|---|---|---:|
| 1 | R-001 | 1 |
| 2 | R-002, R-003, R-004, R-005 | 4 |
| 3 | R-006, R-007 | 2 |
| 4 | R-008, R-009 | 2 |
| 5 | R-010, R-011 | 2 |
| 6 | R-012 | 1 |
| 7 | R-013, R-014, R-015, R-016, R-017, R-018, R-019 | 7 |
| 8 | R-020 | 1 |
| 9 | R-021, R-022 | 2 |
| 10 | R-023, R-025, R-029 | 3 |
| 11 | R-024, R-026, R-027 | 3 |
| 12 | R-028 | 1 |
| 13 | R-030 | 1 |
| 14 | R-031 | 1 |

## Cenários práticos

- Após cadastro, se R-001 for a única Ready, pedido N=5 executa somente R-001. Após merge e pós-merge, R-002/R-003/R-004/R-005 podem ser considerados. Discovery federal e geografia dividem interesse no IBGE: R-002 documenta o contrato; R-005 implementa contra contrato validado, sem assumir descoberta não realizada. Se essa informação ainda não estiver disponível, serializar R-005 ou registrar dependência adicional autorizada. Discovery usa arquivos por fonte, não atualiza catálogo compartilhado simultaneamente.
- R-006 e R-007 podem tocar migrations e registro comum: coordenar numeração, reservar paths e validar integração; se não houver independência real, executar em série.
- Adapters R-013–019 são candidatos a paralelismo quando seus pré-requisitos reais estiverem concluídos; cada um escreve seu próprio módulo e fixtures. Não permitir sete agentes editarem o mesmo registro central, arquivos de composição, migration ou config. Orquestrador reserva escritor e serializa o que não puder ser segregado. Se N=3, selecionar até três elegíveis, não iniciar os demais.
- Uma PR do lote mergeada altera a base das demais. Mesmo que os arquivos sejam independentes, atualizar base, reexecutar validação e renovar autorização vinculada ao novo HEAD conforme protocolo; não tratar aprovação do lote como autorização irrestrita a novos commits.
- R-031 é expansão; não entra no lote de MVP sem autorização específica.

## Checkpoint de despacho (preenchido antes de cada lote)

| Ticket | Pré-requisitos e evidências | Base SHA | Paths de escrita | Recursos isolados | Agente | Elegível? |
|---|---|---|---|---|---|---|
| R-xxx | links / pós-merge | SHA | módulos / arquivos compartilhados | DB, portas, storage | identidade real | Sim / Não + motivo |

Quando não houver N tickets elegíveis, entregar relatório e executar somente os autorizados que satisfaçam os critérios. Não aumentar escopo nem criar trabalho fictício para completar o lote.
