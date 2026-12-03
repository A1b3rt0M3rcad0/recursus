# 06 — Identidade, precedência, tratamento e métricas

## Resolução determinística
1. Exato: namespace+identificador oficial+jurisdição/ano; criar `identity_alias` somente se fonte/documento prova equivalência. CNPJ normalizado e validado (quando aplicável) para entidade, IBGE para município.
2. Composto: exercício+autor ID+beneficiário ID+número oficial+modalidade; exigir unicidade, nenhuma contradição relevante; se código ausente e objeto similar, somente candidato.
3. Candidato: restringir por UF/município, exercício/intervalo e tipo; busca de objeto trigram/full-text, normalizar acentos, abreviações Rua/R., nomes, trechos; preservar original. Classificar candidatos por sinais explicáveis (código, objeto, trecho, CNPJ, ano, autor), não autoaprovar pelo score. Não fundir registros por valor/nome sozinho. Agente/humano investiga e grava evidência.
4. Conflitos: mesma chave com montante/autor/objeto divergente, entidade ou ano incompatível, alocação acima de total, saldo inconsistente, snapshot incompleto. Manter assertions concorrentes; não sobrescrever evidência. Revisão de merge/split reversível, trilha histórica e invalidação dos vínculos afetados.

## Precedência por campo
| Campo | Fonte primária de preferência | Complemento |
|---|---|---|
| Identidade, autor, autorização federal | CGU, ato/documento orçamentário oficial | Transferegov, TCE |
| Plano, instrumento, repasse federal | módulo competente do Transferegov, documento de pagamento oficial | CGU/Tesouro |
| Emenda estadual, autorização | LOA/ato oficial, SEF/ALESC | TCE, planilha |
| Instrumento e repasse estadual | SC Transferências e SEF conforme competência | DOE, TCE |
| Emenda municipal e alteração | LOA/anexos e atos do município | TCE, Convênios |
| Receita local e despesa local | contabilidade/portal municipal, documentos de despesa | TCE/e-Sfinge |
| Tramitação interna | planilha/registro autorizado | documentos e setor responsável |
| Execução física | sistema de projetos/documentos técnicos | não inferir de pagamentos |

Precedência é política por tipo e data de vigência, não ranking absoluto. Fonte agregadora repete fatos já registrados; não criar novo evento quando houver equivalência comprovada. Se fonte primária está stale, indicar data e conflito; não trocar silenciosamente. Seleção manual justificada, versionada e revogável. Toda resposta retorna provenance (source id, record id, data, URL segura quando disponível, valor original, status).

## Indicadores: definições e grão
- Destinado = soma de alocações canônicas únicas e vigentes no recorte. Valor global de emenda quando sem detalhamento territorial NÃO ratear; apresentar separado como não atribuído. Não somar valor da emenda e suas alocações.
- Autorizado = valor aprovado no orçamento conforme fonte; não equivale a destinado/recebido. Repasses previstos e valores globais de instrumento apresentados separadamente.
- Pago na origem = soma líquida dos eventos de pagamento do concedente deduplicados; recebido = eventos/receitas confirmados pelo beneficiário (ou proxy identificado como repasse, nunca recebido comprovado automaticamente). Deduzir devoluções/reversões pertinentes. Pagamento estadual/federal e recebimento municipal não se somam.
- Execução local = despesas efetivamente pagas líquidas atribuídas à emenda com evidência; empenhado/liquidado como métricas separadas, não somá-las entre si.
- Saldo financeiro estimado a executar = recebido líquido menos despesa local paga atribuída, ajustado por devolução/rendimentos apenas quando documentados e no mesmo escopo/período. Não confundir com saldo bancário. Se incompleto, null/estimativa explícita; saldo negativo gera divergência, não clamp.
- A receber = previsto a repassar (mesmo escopo/versão) menos repasse líquido confirmado; condicional a denominador compatível; não presumir obrigação/prazo de pagamento. % execução = executado/recebido, null se denominador ausente/zero ou incompatível.
- Recursos sem projeto = alocações com vínculo ainda não confirmado **no escopo integrado**, distinguir não investigadas, sem candidato e rejeitadas. Apenas beneficiários que exigem projeto entram no denominador definido; não todo tipo de gasto.
- Cobertura = período e fontes completas/parciais, população observada, nº de campos conhecidos/total elegível. Exibir valores não atribuídos e duplicidades pendentes separadamente; não somar candidatos conflitantes. Data de corte e versão do cálculo em todas as APIs/exports.

## Testes mínimos de qualidade
Mesmo fato em CGU e TCE não duplica; parcelas distintas acumulam; valor revisto substitui versão anterior; estorno reduz exatamente; zero explícito ≠ null; emenda 02/2025 ≠ 02/2026; municípios homônimos em UFs distintas; múltiplos autores sem repetir total; instrumento sem emenda válido; despesa não vinculada não imputada; mesmo hash reimportado não duplica; fonte parcial não apaga linhas; erro de CSV mantém quarentena e métricas de cobertura.
