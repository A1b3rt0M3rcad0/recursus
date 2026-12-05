DO $assert$
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 8 THEN
        RAISE EXCEPTION 'expected schema version 8';
    END IF;
    IF NOT has_table_privilege('recursos_app', 'manual_import', 'SELECT') OR
       NOT has_table_privilege('recursos_app', 'manual_import', 'INSERT') OR
       NOT has_table_privilege('recursos_app', 'manual_import', 'UPDATE') OR
       has_table_privilege('recursos_app', 'manual_import', 'DELETE') OR
       NOT has_table_privilege('recursos_app', 'manual_import_row', 'SELECT') OR
       NOT has_table_privilege('recursos_app', 'manual_import_row', 'INSERT') OR
       has_table_privilege('recursos_app', 'manual_import_row', 'UPDATE') OR
       has_table_privilege('recursos_app', 'manual_import_row', 'DELETE') THEN
        RAISE EXCEPTION 'manual import privileges must permit preview/commit and keep rows append-only';
    END IF;
    IF NOT (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = 'manual_import'::regclass) OR
       NOT (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = 'manual_import_row'::regclass) THEN
        RAISE EXCEPTION 'manual imports and rows require forced row-level security';
    END IF;
END
$assert$;

INSERT INTO manual_import
    (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, mapping_version, schema_version, entity_type,
     config_sha256, parser_config, metadata, coverage, report, status, input_count, accepted_count, rejected_count,
     ignored_count, duplicate_count, published_count)
VALUES
    ('11111111-0000-4111-8111-111111111111', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
     'SMOKE-SOURCE', 'private-fixture', '11111111-1111-4111-8111-111111111111', 'private', '4207304',
     'manual-v1', 'v1', 'document', repeat('1',64), '{"content_type":"text/csv"}', '{}', '{}',
     '{"input_count":2,"accepted_count":1,"rejected_count":1,"ignored_count":0,"duplicate_count":0,"published_count":0,"rows":[]}',
     'previewed', 2, 1, 1, 0, 0, 0);
DO $assert$
BEGIN
    BEGIN
        INSERT INTO manual_import
            (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, mapping_version,
             schema_version, entity_type, config_sha256, parser_config, metadata, coverage, report, status,
             input_count, accepted_count, rejected_count, ignored_count, duplicate_count, published_count)
        VALUES ('22222222-0000-4222-8222-222222222222', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
                'SMOKE-SOURCE', 'private-fixture', '11111111-1111-4111-8111-111111111111', 'private', '4207304',
                'missing-report-v1', 'v1', 'document', repeat('2',64), '{"content_type":"text/csv"}', '{}', '{}',
                '{}', 'previewed', 1, 1, 0, 0, 0, 0);
        RAISE EXCEPTION 'manual import report must include all count fields';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;
END
$assert$;
INSERT INTO manual_import
    (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, mapping_version, schema_version,
     entity_type, config_sha256, parser_config, metadata, coverage, report, status, input_count, accepted_count,
     rejected_count, ignored_count, duplicate_count, published_count)
VALUES
    ('33333333-0000-4333-8333-333333333333', 'cccccccc-cccc-4ccc-8ccc-cccccccccccc',
     'SMOKE-SOURCE', 'public-fixture', NULL, 'public', '4305108', 'manual-v1', 'v1', 'document', repeat('3',64),
     '{"content_type":"text/csv"}', '{}', '{}',
     '{"input_count":1,"accepted_count":1,"rejected_count":0,"ignored_count":0,"duplicate_count":0,"published_count":0}',
     'previewed', 1, 1, 0, 0, 0, 0);
INSERT INTO manual_import_row
    (import_id, source_id, dataset_id, tenant_id, visibility, row_number, external_key, observed_at,
     municipality_ibge, status, error_codes, fields)
VALUES
    ('11111111-0000-4111-8111-111111111111', 'SMOKE-SOURCE', 'private-fixture',
     '11111111-1111-4111-8111-111111111111', 'private', 2, 'fixture-row-00123', now(),
     '4207304', 'accepted', '[]', '{"municipality_ibge":"4207304","official_id":"00123"}'),
    ('11111111-0000-4111-8111-111111111111', 'SMOKE-SOURCE', 'private-fixture',
     '11111111-1111-4111-8111-111111111111', 'private', 3, 'fixture-row-00124', NULL,
     '4207304', 'rejected', '["date_ambiguous"]', NULL);

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111', true);
SELECT set_config('app.platform_admin', 'false', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM manual_import WHERE id = '11111111-0000-4111-8111-111111111111') <> 1 OR
       (SELECT count(*) FROM manual_import_row WHERE import_id = '11111111-0000-4111-8111-111111111111') <> 2 THEN
        RAISE EXCEPTION 'tenant A must read its own manual import preview and row report';
    END IF;
    IF (SELECT count(*) FROM manual_import WHERE id = '33333333-0000-4333-8333-333333333333') <> 0 THEN
        RAISE EXCEPTION 'public manual imports must remain hidden from non-admins';
    END IF;
    IF (SELECT count(*) FROM manual_import WHERE tenant_id = '22222222-2222-4222-8222-222222222222') <> 0 THEN
        RAISE EXCEPTION 'tenant A must not read tenant B imports';
    END IF;
    BEGIN
        INSERT INTO manual_import_row
            (import_id, source_id, dataset_id, tenant_id, visibility, row_number, external_key, observed_at,
             municipality_ibge, status, error_codes, fields)
        VALUES ('11111111-0000-4111-8111-111111111111', 'SMOKE-SOURCE', 'private-fixture',
                '22222222-2222-4222-8222-222222222222', 'private', 4, 'cross-tenant-row', now(),
                '4207304', 'accepted', '[]', '{"municipality_ibge":"4207304"}');
        RAISE EXCEPTION 'cross-tenant manual import row insert should be rejected';
    EXCEPTION WHEN insufficient_privilege THEN
        NULL;
    END;
END
$assert$;

RESET ROLE;
DO $assert$
BEGIN
    BEGIN
        INSERT INTO manual_import_row
            (import_id, source_id, dataset_id, tenant_id, visibility, row_number, external_key, observed_at,
             municipality_ibge, status, error_codes, fields)
        VALUES ('11111111-0000-4111-8111-111111111111', 'SMOKE-SOURCE', 'private-fixture',
                '11111111-1111-4111-8111-111111111111', 'private', 5, 'root-city-mismatch', now(),
                '4305108', 'accepted', '[]', '{"municipality_ibge":"4305108"}');
        RAISE EXCEPTION 'manual import row must match its root municipality';
    EXCEPTION WHEN foreign_key_violation THEN
        NULL;
    END;
END
$assert$;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.municipality_ibge', '4305108', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM manual_import_row WHERE import_id = '11111111-0000-4111-8111-111111111111') <> 0 THEN
        RAISE EXCEPTION 'municipality claim must filter manual import rows';
    END IF;
    BEGIN
        INSERT INTO manual_import_row
            (import_id, source_id, dataset_id, tenant_id, visibility, row_number, external_key, observed_at,
             municipality_ibge, status, error_codes, fields)
        VALUES ('11111111-0000-4111-8111-111111111111', 'SMOKE-SOURCE', 'private-fixture',
                '11111111-1111-4111-8111-111111111111', 'private', 4, 'wrong-municipality-row', now(),
                '4305108', 'accepted', '[]', '{"municipality_ibge":"4305108"}');
        RAISE EXCEPTION 'municipality-mismatched row insert should be rejected';
    EXCEPTION WHEN insufficient_privilege OR SQLSTATE '55000' THEN
        NULL;
    END;
END
$assert$;
SELECT set_config('app.municipality_ibge', '4207304', true);

UPDATE manual_import
   SET status = 'committed', published_count = 1, committed_at = now(),
       report = jsonb_set(report, '{published_count}', '1'::jsonb, true)
 WHERE id = '11111111-0000-4111-8111-111111111111';
DO $assert$
BEGIN
    IF (SELECT status <> 'committed' OR published_count <> 1 OR committed_at IS NULL
          FROM manual_import WHERE id = '11111111-0000-4111-8111-111111111111') THEN
        RAISE EXCEPTION 'manual import preview must support one atomic commit';
    END IF;
    BEGIN
        UPDATE manual_import SET mapping_version = 'tampered'
         WHERE id = '11111111-0000-4111-8111-111111111111';
        RAISE EXCEPTION 'manual import mapping must remain immutable after preview';
    EXCEPTION WHEN SQLSTATE '55000' THEN
        NULL;
    END;
    BEGIN
        INSERT INTO manual_import_row
            (import_id, source_id, dataset_id, tenant_id, visibility, row_number, external_key, observed_at,
             municipality_ibge, status, error_codes, fields)
        VALUES ('11111111-0000-4111-8111-111111111111', 'SMOKE-SOURCE', 'private-fixture',
                '11111111-1111-4111-8111-111111111111', 'private', 6, 'after-commit', now(),
                '4207304', 'accepted', '[]', '{"municipality_ibge":"4207304"}');
        RAISE EXCEPTION 'manual import rows must not change after commit';
    EXCEPTION WHEN SQLSTATE '55000' THEN
        NULL;
    END;
END
$assert$;
COMMIT;

DO $assert$
BEGIN
    IF (SELECT status <> 'committed' FROM manual_import WHERE id = '11111111-0000-4111-8111-111111111111') THEN
        RAISE EXCEPTION 'manual import state did not persist after commit';
    END IF;
END
$assert$;
