# Contrato de conciliação e vínculo externo

## Limite da integração

O RECURSOS persiste candidatos, evidências, decisões humanas, vínculos e resultados fornecidos pelo consumidor. Ele não possui cliente estrutural nem executa escrita no CONGRES. O consumidor deve buscar o snapshot externo, apresentar a evidência para aprovação e, se autorizado, aplicar a mudança no sistema de origem. O resultado e o readback são registrados depois, com versão, hash observado e hash corrente esperado.

## Sequência e estados

`candidate` → `investigating` → `proposed` → `approved` → `applied` → `verified`.

Uma decisão também pode produzir `rejected`; falha externa confirmada antes de qualquer efeito produz `failed`; divergência de versão ou reversão registrada produz `stale`. Cada evidência, proposta e decisão guarda o hash do snapshot externo que a embasou. A proposta identifica a versão da evidência e não equivale à aprovação. A aprovação guarda ator humano e versão exata. Evidência nova invalida a aprovação. O snapshot pertence à referência externa compartilhada por todas as conciliações do tenant; quando seu hash muda, todas as aprovações e propostas vinculadas ao hash anterior são invalidadas. A conciliação volta a `investigating`, exige evidência capturada no snapshot novo, nova proposta e aprovação humana.

O vínculo usa `pending_external` antes da ação externa, `external_applied_pending_record` após confirmação sem readback, `verified` após readback compatível, `failed` somente quando o consumidor envia `no_effect_confirmed: true` e confirma que a escrita não produziu efeito, e `revoked` depois de falha encerrada ou reversão externa confirmada. A confirmação fica registrada no evento append-only. No máximo um vínculo pendente pode existir para a mesma referência externa. Enquanto houver vínculo pendente ou sem readback, nenhuma conciliação associada à referência pode trocar o snapshot, e a conciliação do vínculo não pode ser alterada ou revogada localmente. Uma aplicação confirmada nunca volta a `failed`; é necessário readback de reversão `0.00` para liberar a reserva. Divergência de valor fica registrada como divergência e mantém a reserva financeira até correção ou reversão confirmada.

## Dinheiro, concorrência e reversão

Valores são strings decimais BRL e comparados em centavos inteiros. Valores desconhecidos não permitem criar vínculos. A reserva é somada por alocação global, entre tenants; cada escrita bloqueia a linha de alocação e a linha agregada protegida por função `SECURITY DEFINER` com papel restrito. Duas gravações concorrentes não podem exceder o teto. Reduzir ou anular o valor alocado abaixo da reserva ativa também é recusado pelo banco.

Somente um vínculo `failed`, confirmado sem efeito externo, pode ser encerrado localmente; esse encerramento libera a reserva. Um vínculo `pending_external` pode já estar em execução e não pode ser revogado. Depois que a escrita externa foi confirmada, a reserva só é liberada por resultado `reversed`, com novo hash e readback `0.00`. Isso representa uma compensação já executada pelo consumidor e observada na origem. A rota de revogação local não declara nem simula rollback externo.

## Idempotência, versão e isolamento

Comandos exigem `Idempotency-Key` entre 16 e 128 caracteres. A chave, nome do comando e hash canônico da solicitação são persistidos por tenant na mesma transação que a mudança. Retry idêntico reproduz o resultado; reutilização com outro conteúdo retorna conflito.

Cada alteração exige `expected_version`. Atualizar um snapshot compartilhado e anexar evidência exigem `expected_current_snapshot_hash`. Para resultados externos, qualquer hash corrente enviado é comparado sob lock, mesmo quando não há hash novo; a interface MCP exige `before_hash` em todo resultado e a REST o exige quando envia `snapshot_hash`. Assim, um resultado ou readback atrasado não pode ser atribuído a um snapshot mais recente nem liberar uma reserva. O serviço valida autorização antes do repositório; o PostgreSQL aplica RLS forçada por tenant. Referências a observações privadas devem pertencer ao tenant solicitado; observações públicas podem ser anexadas. Dados de decisão, evidência e eventos são append-only. Nenhuma requisição permite escolher ator ou tenant no corpo.

## Rotas REST

Consulte `openapi.v1.json` para os schemas e códigos de resposta.

| Rota | Scope | Uso |
|---|---|---|
| `POST /v1/reconciliations` | `reconciliation:propose` | Criar candidato e fixar hash externo observado. |
| `POST /v1/reconciliations/{id}/external-snapshot` | `reconciliation:propose` | Atualizar snapshot antes da decisão; invalida aprovação. |
| `POST /v1/reconciliations/{id}/evidence` | `reconciliation:propose` | Acrescentar observação ou localizador externo. |
| `POST /v1/reconciliations/{id}/proposals` | `reconciliation:propose` | Criar proposta versionada. |
| `POST /v1/reconciliations/{id}/decisions` | `reconciliation:approve` | Aprovar ou rejeitar como usuário humano. |
| `GET /v1/reconciliations/{id}` | `reconciliation:read` | Ler conciliação, evidência, decisões e histórico. |
| `POST /v1/external-links` | `reconciliation:apply` | Reservar vínculo aprovado sem chamar a origem externa. |
| `POST /v1/external-links/{id}/results` | `reconciliation:apply` | Registrar aplicação, falha, readback ou reversão já observada. |
| `POST /v1/external-links/{id}/revocations` | `reconciliation:apply` | Revogar vínculo sem efeito externo pendente. |
| `GET /v1/external-links/{id}` | `reconciliation:read` | Ler vínculo, readback e eventos. |

Respostas de auditoria não incluem corpo, token nem mensagem SQL. A auditoria é gravada após a transação; se estiver indisponível, a API retorna 503 e o retry idempotente permite recuperar o resultado.
