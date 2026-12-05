INSERT INTO data_source (id, name, scope, discovery_status, official_url, proposed_method, adapter_verified)
VALUES ('SMOKE-SYNC', 'Synthetic unstable sync source', 'municipal', 'P', 'https://example.invalid/sync', 'synthetic worker fixture', true);

INSERT INTO dataset
    (source_id, id, name, adapter_version, schema_version, auth_ref, coverage, pagination_type,
     cadence, manifest_keys, source_timezone, visibility, license)
VALUES ('SMOKE-SYNC', 'unstable-source', 'Unstable synthetic dataset', 'smoke-v1', 'v1', 'none',
        '{"synthetic":true}', 'cursor', 'manual', '["external_key"]', 'UTC', 'public', 'synthetic-only');

INSERT INTO dataset
    (source_id, id, name, adapter_version, schema_version, auth_ref, coverage, pagination_type,
     cadence, manifest_keys, source_timezone, visibility, license)
VALUES ('SMOKE-SYNC', 'scheduled-fixture', 'Synthetic daily schedule', 'smoke-v1', 'v1', 'none',
        '{"synthetic":true}', 'cursor', 'daily', '["external_key"]', 'America/Sao_Paulo', 'public', 'synthetic-only');

INSERT INTO municipality (ibge, uf, name) VALUES ('4207304', 'SC', 'Imbituba')
ON CONFLICT (ibge) DO NOTHING;
INSERT INTO tenant (id, name, municipality_ibge)
VALUES ('11111111-1111-4111-8111-111111111111', 'Synthetic tenant', '4207304');

INSERT INTO dataset
    (source_id, id, name, adapter_version, schema_version, auth_ref, coverage, pagination_type,
     cadence, manifest_keys, source_timezone, visibility, license)
VALUES ('SMOKE-SYNC', 'private-fixture', 'Synthetic private dataset', 'smoke-v1', 'v1', 'none',
        '{"synthetic":true}', 'cursor', 'manual', '["external_key"]', 'UTC', 'private', 'synthetic-only');

INSERT INTO data_source (id, name, scope, discovery_status, official_url, proposed_method, adapter_verified)
VALUES ('SMOKE-ADMISSION', 'Synthetic queue admission source', 'municipal', 'P', 'https://example.invalid/admission', 'synthetic admission fixture', true);

INSERT INTO dataset
    (source_id, id, name, adapter_version, schema_version, auth_ref, coverage, pagination_type,
     cadence, manifest_keys, source_timezone, visibility, license)
VALUES ('SMOKE-ADMISSION', 'private-fixture', 'Synthetic admission private dataset', 'smoke-v1', 'v1', 'none',
        '{"synthetic":true}', 'cursor', 'manual', '["external_key"]', 'UTC', 'private', 'synthetic-only'),
       ('SMOKE-ADMISSION', 'public-fixture', 'Synthetic admission public dataset', 'smoke-v1', 'v1', 'none',
        '{"synthetic":true}', 'cursor', 'manual', '["external_key"]', 'UTC', 'public', 'synthetic-only');

INSERT INTO data_source (id, name, scope, discovery_status, official_url, proposed_method, adapter_verified)
VALUES ('SMOKE-ADMISSION-RACE', 'Synthetic concurrent admission source', 'municipal', 'P', 'https://example.invalid/admission-race', 'synthetic admission fixture', true);

INSERT INTO dataset
    (source_id, id, name, adapter_version, schema_version, auth_ref, coverage, pagination_type,
     cadence, manifest_keys, source_timezone, visibility, license)
VALUES ('SMOKE-ADMISSION-RACE', 'public-fixture', 'Synthetic concurrent admission dataset', 'smoke-v1', 'v1', 'none',
        '{"synthetic":true}', 'cursor', 'manual', '["external_key"]', 'UTC', 'public', 'synthetic-only');
