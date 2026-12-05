# SC-01 — SC Transferências / CGE

## Estado de descoberta

Os endereços públicos relacionados a SC Transferências, à publicação de dados abertos e à página de downloads foram repetidos em P28–P30 em 2026-12-05. O proxy negou o túnel CONNECT antes de TLS (curl 56, HTTP de origem 000); nenhum servidor de origem respondeu. P07–P09 registram as tentativas de 2026-12-04. O anúncio de arquivos 2012–2023 continua sendo apenas o que a spec do projeto reporta; os CSVs, o dicionário, a atualização depois de 2023, a licença e a cobertura para Imbituba não foram observados.

`candidate-v1` é a versão do mapeamento local, não uma versão do schema oficial. O pacote `internal/adapters/sc_transferencias` valida CSVs locais contra os campos candidatos do manifest e exige que o exercício informado corresponda ao valor da linha quando `exercise` estiver presente. O contrato deixa o layout selecionável por exercício/header row, mas nenhum layout histórico foi confirmado.

## Separação dos datasets

- `transferencias_instrumentos` preserva o código do instrumento como texto; valores planejados e transferidos ficam como valores decimais exatos separados.
- `repasses_eventos` usa o par de código do instrumento e ID candidato do evento; repasse/devolução permanece evento e não é somado outra vez ao valor do instrumento.
- `despesas_prestacao` mantém documento de despesa separado de instrumento e repasse. Ela não multiplica o valor recebido.

IDs, números de instrumento, portaria e códigos municipais ficam em texto para preservar zeros e formatos. O valor original da célula continua em `source_fields`; `normalized_amounts` é uma forma decimal exata derivada sob os separadores explicitamente informados. Layout, status e relacionamentos são candidatos até confronto com export oficial.

## Importação manual auditável

O projeto tem preview e commit manual auditável em `POST /v1/sources/{source_id}/datasets/{dataset_id}/imports`, com upload do arquivo original, hash SHA-256, mapeamento/configuração versionados, contagens, linhas em quarentena e commit transacional. Antes do preview, o dataset precisa estar registrado no catálogo; registro e commit seguem os papéis de source operator/platform admin e a visibilidade/tenant configurados. Este issue não registra um dataset público nem autoriza upload de dados reais.

Para uma exportação oficial autorizada:

1. Preserve o arquivo original e registre URL oficial, data de exportação, exercício, filtros, licença/termos, delimitador, encoding, separadores numéricos e qualquer versão indicada pelo portal.
2. Envie `state_candidate` no mesmo preview manual. A API chama `sc_transferencias.ImportCSV` antes do parser genérico e rejeita exercício divergente, cabeçalho fora do mapping selecionado ou linha inválida; a prova de preflight, opção selecionada e fingerprint ficam em `metadata.state_candidate_preflight`. O retorno continua candidato e não grava fatos canônicos.
3. Inclua uma coluna externa textual e mapping versionado. Para uma fotografia sem data por linha, informe `state_candidate.observed_at` como instante da captura; a API usa esse mesmo instante como `parser.observed_at`. Não use o exercício como data de evento. Se o export tiver data por linha, mapeie-a como campo próprio e mantenha `observed_at` como instante de captura.
4. Revise accepted/rejected/duplicate counts, fingerprint, hash e coverage antes de commit. Não marque cobertura como completa se os filtros/anos exportados não forem demonstrados.

Exemplo reduzido de metadados multipart do preview (o mapping de uma carga real deve incluir todos os campos autorizados do dataset):

```json
{
  "mapping_version": "sc01-candidate-v1",
  "entity_type": "instrument",
  "state_candidate": {
    "exercise": 2023,
    "layout_version": "candidate-v1",
    "encoding": "utf-8",
    "delimiter": ";",
    "header_row": 1,
    "decimal_separator": ",",
    "thousands_separator": ".",
    "observed_at": "2026-12-05T13:00:00Z"
  },
  "parser": {
    "encoding": "utf-8",
    "delimiter": ";",
    "header_row": 1,
    "external_key_column": "instrument_code",
    "columns": {
      "instrument_code": {"target": "instrument_code", "type": "identifier", "required": true},
      "planned_amount_brl": {"target": "planned_amount_brl", "type": "money", "required": true}
    }
  },
  "metadata": {"layout_version": "candidate-v1", "exercise": 2023, "decimal_separator": ",", "thousands_separator": "."},
  "coverage": {"exercise": 2023, "verified": false},
  "source_url": "URL exata da página/exportação oficial",
  "source_version": "rótulo de versão informado pelo export",
  "response_metadata": {}
}
```

O exemplo usa `state_candidate.observed_at` para representar a hora em que a fotografia manual foi observada, pois os schemas candidatos dos instrumentos não contêm uma data por linha. Datas de evento disponíveis no export devem continuar mapeadas como campos próprios. Não promover amostras sintéticas nem habilitar ingestão automática.
