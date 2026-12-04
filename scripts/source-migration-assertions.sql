INSERT INTO data_source (id, name, scope, discovery_status, official_url, proposed_method)
VALUES ('SMOKE-SOURCE', 'Synthetic source', 'municipal', 'P', 'https://example.invalid/source', 'manual test');
INSERT INTO dataset
    (source_id, id, name, adapter_version, schema_version, auth_ref, coverage, pagination_type, cadence,
     manifest_keys, source_timezone, visibility, license)
VALUES ('SMOKE-SOURCE', 'private-fixture', 'Private fixture', 'manual-v1', 'v1', 'none', '{"status":"not_verified"}',
        'manual', 'manual', '["external_key"]', 'UTC', 'private', 'synthetic'),
       ('SMOKE-SOURCE', 'public-fixture', 'Public fixture', 'manual-v1', 'v1', 'none', '{"status":"not_verified"}',
        'manual', 'manual', '["external_key"]', 'UTC', 'public', 'synthetic');

DO $assert$
BEGIN
    BEGIN
        INSERT INTO dataset
            (source_id, id, name, adapter_version, schema_version, auth_ref, coverage, pagination_type, cadence,
             manifest_keys, source_timezone, visibility, license)
        VALUES ('SMOKE-SOURCE', 'invalid-manifest', 'Invalid manifest', 'manual-v1', 'v1', 'none', '{}',
                'manual', 'manual', '{}', 'UTC', 'private', 'synthetic');
        RAISE EXCEPTION 'dataset manifest keys must be a JSON array';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;
END
$assert$;

INSERT INTO raw_artifact
    (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, content_sha256, storage_key, content_type, size_bytes, version, fetched_at)
VALUES
    ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'SMOKE-SOURCE', 'private-fixture', '11111111-1111-4111-8111-111111111111', 'private', '4207304', 'fixture-a', repeat('a',64), 'sha256/aa/aa/'||repeat('a',64), 'text/csv', 12, 1, now()),
    ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', 'SMOKE-SOURCE', 'private-fixture', '22222222-2222-4222-8222-222222222222', 'private', '4305108', 'fixture-b', repeat('b',64), 'sha256/bb/bb/'||repeat('b',64), 'text/csv', 12, 1, now()),
    ('cccccccc-cccc-4ccc-8ccc-cccccccccccc', 'SMOKE-SOURCE', 'public-fixture', NULL, 'public', '4305108', 'public-fixture', repeat('c',64), 'sha256/cc/cc/'||repeat('c',64), 'text/csv', 12, 1, now());
INSERT INTO observation
    (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, observed_at, content_sha256, schema_version, mapping_version, entity_type, metadata, coverage, fields, version)
VALUES
    ('aaaaaaaa-0000-4000-8000-aaaaaaaaaaaa', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'SMOKE-SOURCE', 'private-fixture', '11111111-1111-4111-8111-111111111111', 'private', '4207304', 'fixture-a', now(), repeat('a',64), 'v1', 'm1', 'document', '{"record_kind":"fixture"}', '{"period":"2026"}', '{"municipality_ibge":"4207304"}', 1),
    ('bbbbbbbb-0000-4000-8000-bbbbbbbbbbbb', 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', 'SMOKE-SOURCE', 'private-fixture', '22222222-2222-4222-8222-222222222222', 'private', '4305108', 'fixture-b', now(), repeat('b',64), 'v1', 'm1', 'document', '{}', '{}', '{"municipality_ibge":"4305108"}', 1),
    ('cccccccc-0000-4000-8000-cccccccccccc', 'cccccccc-cccc-4ccc-8ccc-cccccccccccc', 'SMOKE-SOURCE', 'public-fixture', NULL, 'public', '4305108', 'public-fixture', now(), repeat('c',64), 'v1', 'm1', 'document', '{}', '{}', '{"municipality_ibge":"4305108"}', 1);

DO $assert$
BEGIN
    BEGIN
        INSERT INTO observation
            (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, observed_at,
             content_sha256, schema_version, mapping_version, entity_type, metadata, coverage, fields, version)
        VALUES ('dddddddd-0000-4000-8000-dddddddddddd', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'SMOKE-SOURCE',
                'private-fixture', '11111111-1111-4111-8111-111111111111', 'private', '4207304', 'fixture-a', now(),
                repeat('a',64), 'v1', 'invalid-metadata', 'document', '[]', '{}', '{"municipality_ibge":"4207304"}', 2);
        RAISE EXCEPTION 'observation metadata must be a JSON object';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;
    BEGIN
        INSERT INTO observation
            (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, observed_at,
             content_sha256, schema_version, mapping_version, entity_type, metadata, coverage, fields, version)
        VALUES ('eeeeeeee-0000-4000-8000-eeeeeeeeeeee', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'SMOKE-SOURCE',
                'private-fixture', '11111111-1111-4111-8111-111111111111', 'private', '4207304', 'fixture-a', now(),
                repeat('a',64), 'v1', 'invalid-coverage', 'document', '{}', '[]', '{"municipality_ibge":"4207304"}', 2);
        RAISE EXCEPTION 'observation coverage must be a JSON object';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;
END
$assert$;

DO $assert$
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 4 THEN
        RAISE EXCEPTION 'expected schema version 4';
    END IF;
    IF NOT has_column_privilege('recursos_app', 'observation', 'metadata', 'SELECT') OR
       NOT has_column_privilege('recursos_app', 'observation', 'coverage', 'SELECT') OR
       (SELECT metadata->>'record_kind' FROM observation WHERE id = 'aaaaaaaa-0000-4000-8000-aaaaaaaaaaaa') <> 'fixture' OR
       (SELECT coverage->>'period' FROM observation WHERE id = 'aaaaaaaa-0000-4000-8000-aaaaaaaaaaaa') <> '2026' OR
       (SELECT tenant_id IS NOT NULL FROM raw_artifact WHERE id = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc') OR
       (SELECT tenant_id IS NULL FROM raw_artifact WHERE id = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa') OR
       (SELECT adapter_version <> 'manual-v1' OR auth_ref <> 'none' OR pagination_type <> 'manual' OR
               cadence <> 'manual' OR manifest_keys ->> 0 <> 'external_key' OR source_timezone <> 'UTC'
          FROM dataset WHERE source_id = 'SMOKE-SOURCE' AND id = 'private-fixture') THEN
        RAISE EXCEPTION 'observation metadata/coverage or public/private tenant representation is invalid';
    END IF;
    IF NOT has_table_privilege('recursos_app', 'raw_artifact', 'SELECT') OR
       NOT has_table_privilege('recursos_app', 'raw_artifact', 'INSERT') OR
       has_table_privilege('recursos_app', 'raw_artifact', 'UPDATE') OR
       has_table_privilege('recursos_app', 'raw_artifact', 'DELETE') THEN
        RAISE EXCEPTION 'raw artifacts must be selectable/insertable and append-only';
    END IF;
    IF NOT has_table_privilege('recursos_app', 'observation', 'SELECT') OR
       NOT has_table_privilege('recursos_app', 'observation', 'INSERT') OR
       has_table_privilege('recursos_app', 'observation', 'UPDATE') OR
       has_table_privilege('recursos_app', 'observation', 'DELETE') THEN
        RAISE EXCEPTION 'observations must be selectable/insertable and append-only';
    END IF;
    IF NOT (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = 'raw_artifact'::regclass) OR
       NOT (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = 'observation'::regclass) THEN
        RAISE EXCEPTION 'raw artifact and observation tables require forced row-level security';
    END IF;
END
$assert$;

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111', true);
SELECT set_config('app.platform_admin', 'false', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM raw_artifact WHERE id IN (
        'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
        'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
        'cccccccc-cccc-4ccc-8ccc-cccccccccccc'
    )) <> 2 THEN
        RAISE EXCEPTION 'tenant A must read its private artifact and public artifact, but not tenant B';
    END IF;
    IF (SELECT count(*) FROM observation WHERE id IN (
        'aaaaaaaa-0000-4000-8000-aaaaaaaaaaaa',
        'bbbbbbbb-0000-4000-8000-bbbbbbbbbbbb',
        'cccccccc-0000-4000-8000-cccccccccccc'
    )) <> 2 THEN
        RAISE EXCEPTION 'tenant A must read its private observation and public observation, but not tenant B';
    END IF;
END
$assert$;
SELECT set_config('app.municipality_ibge', '4207304', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM raw_artifact WHERE id IN (
        'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
        'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
        'cccccccc-cccc-4ccc-8ccc-cccccccccccc'
    )) <> 1 OR
       (SELECT count(*) FROM observation WHERE id IN (
        'aaaaaaaa-0000-4000-8000-aaaaaaaaaaaa',
        'bbbbbbbb-0000-4000-8000-bbbbbbbbbbbb',
        'cccccccc-0000-4000-8000-cccccccccccc'
    )) <> 1 THEN
        RAISE EXCEPTION 'municipality claim must filter raw artifacts and observations';
    END IF;
END
$assert$;
SELECT set_config('app.municipality_ibge', '4305108', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM raw_artifact WHERE id IN (
        'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
        'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
        'cccccccc-cccc-4ccc-8ccc-cccccccccccc'
    )) <> 1 OR
       (SELECT count(*) FROM observation WHERE id IN (
        'aaaaaaaa-0000-4000-8000-aaaaaaaaaaaa',
        'bbbbbbbb-0000-4000-8000-bbbbbbbbbbbb',
        'cccccccc-0000-4000-8000-cccccccccccc'
    )) <> 1 THEN
        RAISE EXCEPTION 'municipality claim must filter shared public records too';
    END IF;
END
$assert$;
DO $assert$
BEGIN
    BEGIN
        INSERT INTO raw_artifact
            (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, content_sha256, storage_key, content_type, size_bytes, version, fetched_at)
        VALUES ('dddddddd-dddd-4ddd-8ddd-dddddddddddd', 'SMOKE-SOURCE', 'private-fixture', '22222222-2222-4222-8222-222222222222', 'private', '4305108', 'out-of-scope', repeat('d',64), 'sha256/dd/dd/'||repeat('d',64), 'text/csv', 1, 1, now());
        RAISE EXCEPTION 'cross-tenant insert should be rejected';
    EXCEPTION WHEN insufficient_privilege THEN
        NULL;
    END;
    BEGIN
        PERFORM set_config('app.municipality_ibge', '4305108', true);
        INSERT INTO raw_artifact
            (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, content_sha256, storage_key, content_type, size_bytes, version, fetched_at)
        VALUES ('dddddddd-dddd-4ddd-8ddd-dddddddddddd', 'SMOKE-SOURCE', 'private-fixture', '11111111-1111-4111-8111-111111111111', 'private', '4207304', 'municipality-mismatch', repeat('d',64), 'sha256/dd/dd/'||repeat('d',64), 'text/csv', 1, 1, now());
        RAISE EXCEPTION 'municipality-mismatched insert should be rejected';
    EXCEPTION WHEN insufficient_privilege THEN
        NULL;
    END;
END
$assert$;
COMMIT;

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111', true);
SELECT set_config('app.platform_admin', 'false', true);
DO $assert$
BEGIN
    BEGIN
        INSERT INTO raw_artifact
            (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, content_sha256, storage_key, content_type, size_bytes, version, fetched_at)
        VALUES ('eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', 'SMOKE-SOURCE', 'public-fixture', NULL, 'public', '4305108', 'unapproved-public', repeat('e',64), 'sha256/ee/ee/'||repeat('e',64), 'text/csv', 1, 1, now());
        RAISE EXCEPTION 'public artifact writes require platform admin';
    EXCEPTION WHEN insufficient_privilege THEN
        NULL;
    END;
END
$assert$;
COMMIT;

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111', true);
SELECT set_config('app.platform_admin', 'true', true);
INSERT INTO raw_artifact
    (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, content_sha256, storage_key, content_type, size_bytes, version, fetched_at)
VALUES ('ffffffff-ffff-4fff-8fff-ffffffffffff', 'SMOKE-SOURCE', 'public-fixture', NULL, 'public', '4305108', 'approved-public', repeat('f',64), 'sha256/ff/ff/'||repeat('f',64), 'text/csv', 1, 1, now());
COMMIT;
