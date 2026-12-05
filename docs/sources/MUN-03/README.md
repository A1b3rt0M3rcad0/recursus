# MUN-03 — Planilha de Convênios (somente leitura)

O manifesto permanece `UNAVAILABLE_IN_ENVIRONMENT`. Não há ID da planilha, GIDs/ranges nem binding de credencial no repositório ou neste ambiente; por isso nenhum recurso privado foi acessado. O mapeamento das seis abas em `manifest.json` e `04-ingestao.md` é apenas o relatado na spec do projeto. Os fixtures locais são sintéticos e não confirmam o conteúdo atual da planilha.

## Configuração privada e leitura

`internal/adapters/google_sheets` exige configuração efêmera por tenant: resource ID, seis ranges A1 limitados, referência de credencial vinculada ao mesmo tenant e os escopos `spreadsheets.readonly` e `drive.metadata.readonly`. O leitor autorizado fixa o resource ID e permite somente os seis ranges configurados; IDs, ranges, referências de segredo e tokens são omitidos da serialização. A origem é chamada somente por `GET`; o contrato do leitor não oferece métodos de escrita e a política de redirecionamento não segue respostas para outro host.

O adaptador consulta a revisão do arquivo antes e depois de ler os seis ranges. Se ela mudar durante a captura, descarta todos os valores e repete o snapshot uma vez; uma segunda mudança falha sem produzir snapshot parcial. O hash do snapshot cobre apenas o envelope e os campos allowlisted já redigidos, não o payload bruto da planilha. A revisão é representada por hash; o ID e os ranges não aparecem no resultado.

## Layout candidato e privacidade

O layout `mun03-reported-v1` seleciona colunas por alias de cabeçalho e posição reportada. Cabeçalhos deslocados geram aviso; cabeçalhos duplicados só são desambiguados pela posição explícita. Abas de vereadores pulam a linha de metadados e usam o cabeçalho informado na linha 2. Nenhum identificador de linha/aba é tratado como chave estável.

Colunas bancárias e campos administrativos livres ficam fora dos candidatos. Texto allowlisted é redigido para CPF, telefone, e-mail e menções a banco/conta/Pix. Exercício ausente não é inferido do nome da aba; exercício explícito fora de quatro dígitos fica marcado para revisão. Valores monetários só são normalizados quando a representação é inequívoca; texto composto permanece sem valor numérico normalizado. Se um campo de referência contiver vários IDs separados por “e”, cada ID vira um candidato relacionado ao hash do registro; o total reportado permanece uma única vez no registro da linha.

Situação, portaria, DOE, SGP-e, datas e valores são alegações administrativas não verificadas. A coluna reportada como “pago” pode conter datas e permanece `payment_column_date_candidate`; o adaptador não cria valor pago nem evidência de desembolso. Situação de planilha não prova empenho, repasse, publicação ou pagamento. Snapshots devem permanecer privados e submetidos a revisão antes de qualquer persistência/publicação.

## Estado de aceite

CI e testes usam apenas readers e dados sintéticos. A integração do token com secret manager, ID/ranges autorizados, cabeçalhos oficiais atuais, licença, cobertura e smoke de três linhas exigem configuração autorizada. Até lá, ingestão automática permanece desativada e `source_schema_verified=false`, `completeness=unknown`.
