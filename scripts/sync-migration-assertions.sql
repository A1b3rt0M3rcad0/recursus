DO $assert$
DECLARE table_name text;
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 5 THEN
        RAISE EXCEPTION 'expected schema version 5';
    END IF;
    FOREACH table_name IN ARRAY ARRAY['sync_run','sync_partition','sync_checkpoint','sync_partition_lease','sync_snapshot'] LOOP
        IF NOT (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = table_name::regclass) THEN
            RAISE EXCEPTION 'sync table % requires forced row level security', table_name;
        END IF;
        IF NOT has_table_privilege('recursos_app', table_name, 'SELECT') OR
           NOT has_table_privilege('recursos_app', table_name, 'INSERT') OR
           NOT has_table_privilege('recursos_app', table_name, 'UPDATE') OR
           NOT has_table_privilege('recursos_app', table_name, 'DELETE') THEN
            RAISE EXCEPTION 'worker role lacks queue privileges on %', table_name;
        END IF;
    END LOOP;
END
$assert$;

INSERT INTO sync_run (id, source_id, dataset_id, run_key, request_hash, status, coverage, started_at, finished_at)
VALUES ('10000000-0000-4000-8000-000000000001', 'SMOKE-SOURCE', 'private-fixture', 'scheduler:migration', repeat('a',64), 'succeeded', '{"synthetic":true}', now(), now())
ON CONFLICT DO NOTHING;
INSERT INTO sync_run (source_id, dataset_id, run_key, request_hash, coverage)
VALUES ('SMOKE-SOURCE', 'private-fixture', 'scheduler:migration', repeat('a',64), '{"synthetic":true}')
ON CONFLICT (source_id, dataset_id, tenant_id, run_key) DO NOTHING;
INSERT INTO sync_run (id, source_id, dataset_id, tenant_id, run_key, request_hash, coverage)
VALUES ('10000000-0000-4000-8000-000000000003', 'SMOKE-SOURCE', 'private-fixture',
        '11111111-1111-4111-8111-111111111111', 'scheduler:tenant-migration', repeat('b',64), '{"synthetic":true}')
ON CONFLICT DO NOTHING;

INSERT INTO sync_partition (id, run_id, partition_key, status, attempts, input_count, accepted_count, published_count, started_at, finished_at)
VALUES ('10000000-0000-4000-8000-000000000002', '10000000-0000-4000-8000-000000000001', 'page:1', 'succeeded', 1, 2, 2, 2, now(), now())
ON CONFLICT DO NOTHING;
INSERT INTO sync_partition (id, run_id, partition_key)
VALUES ('10000000-0000-4000-8000-000000000004', '10000000-0000-4000-8000-000000000003', 'tenant:page:1')
ON CONFLICT DO NOTHING;
INSERT INTO sync_checkpoint (source_id, dataset_id, partition_key, cursor, committed_run_id)
VALUES ('SMOKE-SOURCE', 'private-fixture', 'page:1', '{"next":"2"}', '10000000-0000-4000-8000-000000000001')
ON CONFLICT (source_id, dataset_id, tenant_id, partition_key) DO UPDATE SET cursor = EXCLUDED.cursor;
INSERT INTO sync_snapshot (source_id, dataset_id, run_id, is_current, coverage, input_count, accepted_count,
                           rejected_count, ignored_count, duplicate_count, published_count)
VALUES ('SMOKE-SOURCE', 'private-fixture', '10000000-0000-4000-8000-000000000001', true,
        '{"synthetic":true}', 2, 2, 0, 0, 0, 2)
ON CONFLICT (run_id) DO NOTHING;

DO $assert$
BEGIN
    IF (SELECT count(*) FROM sync_run WHERE run_key = 'scheduler:migration') <> 1 OR
       (SELECT count(*) FROM sync_partition WHERE run_id = '10000000-0000-4000-8000-000000000001') <> 1 OR
       (SELECT cursor->>'next' FROM sync_checkpoint WHERE source_id = 'SMOKE-SOURCE' AND dataset_id = 'private-fixture' AND partition_key = 'page:1') <> '2' OR
       (SELECT count(*) FROM sync_snapshot WHERE run_id = '10000000-0000-4000-8000-000000000001' AND is_current) <> 1 THEN
        RAISE EXCEPTION 'sync run idempotency, checkpoint or current snapshot assertion failed';
    END IF;
END
$assert$;

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111', true);
SELECT set_config('app.platform_admin', 'false', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM sync_run WHERE run_key = 'scheduler:migration') <> 0 OR
       (SELECT count(*) FROM sync_run WHERE run_key = 'scheduler:tenant-migration') <> 1 OR
       (SELECT count(*) FROM sync_partition WHERE id = '10000000-0000-4000-8000-000000000004') <> 1 THEN
        RAISE EXCEPTION 'tenant-scoped sync RLS did not expose only the authorized tenant run and partitions';
    END IF;
END
$assert$;
SELECT set_config('app.tenant_ids', '', true);
SELECT set_config('app.platform_admin', 'true', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM sync_run WHERE run_key IN ('scheduler:migration','scheduler:tenant-migration')) <> 2 THEN
        RAISE EXCEPTION 'worker scope could not read sync queue';
    END IF;
END
$assert$;
COMMIT;
