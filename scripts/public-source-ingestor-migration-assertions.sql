BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111', true);
SELECT set_config('app.platform_admin', 'false', true);
SELECT set_config('app.public_source_ingestor', 'true', true);
INSERT INTO raw_artifact
    (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, content_sha256,
     storage_key, content_type, size_bytes, version, fetched_at)
VALUES
    ('12345678-1234-4234-8234-123456789012', 'SMOKE-SOURCE', 'public-fixture', NULL, 'public', '',
     'fed01-worker-fixture', repeat('1',64), 'sha256/11/11/'||repeat('1',64), 'application/json', 2, 1, now());
INSERT INTO observation
    (id, artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key,
     observed_at, content_sha256, schema_version, mapping_version, entity_type, metadata, coverage, fields, version)
VALUES
    ('12345678-1234-4234-8234-123456789013', '12345678-1234-4234-8234-123456789012',
     'SMOKE-SOURCE', 'public-fixture', NULL, 'public', '', 'fed01-worker-fixture', now(), repeat('1',64),
     'v1', 'fed01-candidate-v1', 'amendment', '{}', '{"completeness":"unknown"}', '{"budget_year":2025}', 1);
COMMIT;

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111', true);
SELECT set_config('app.platform_admin', 'false', true);
SELECT set_config('app.public_source_ingestor', 'false', true);
DO $assert$
BEGIN
    BEGIN
        INSERT INTO raw_artifact
            (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge, external_key, content_sha256,
             storage_key, content_type, size_bytes, version, fetched_at)
        VALUES
            ('12345678-1234-4234-8234-123456789014', 'SMOKE-SOURCE', 'public-fixture', NULL, 'public', '',
             'unapproved-worker-fixture', repeat('2',64), 'sha256/22/22/'||repeat('2',64), 'application/json', 2, 1, now());
        RAISE EXCEPTION 'public source writes without the source-ingestor capability must be rejected';
    EXCEPTION WHEN insufficient_privilege THEN
        NULL;
    END;
END
$assert$;
ROLLBACK;

DO $assert$
BEGIN
    IF (SELECT COUNT(*) FROM schema_migrations WHERE version = 12) <> 1 OR
       NOT EXISTS (
           SELECT 1 FROM pg_policies
           WHERE schemaname = 'public' AND tablename = 'raw_artifact'
             AND policyname = 'raw_artifact_tenant_insert'
             AND with_check LIKE '%app.public_source_ingestor%'
       ) OR
       NOT EXISTS (
           SELECT 1 FROM pg_policies
           WHERE schemaname = 'public' AND tablename = 'observation'
             AND policyname = 'observation_tenant_insert'
             AND with_check LIKE '%app.public_source_ingestor%'
       ) THEN
        RAISE EXCEPTION 'public source ingestor RLS migration is incomplete';
    END IF;
END
$assert$;

