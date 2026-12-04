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
