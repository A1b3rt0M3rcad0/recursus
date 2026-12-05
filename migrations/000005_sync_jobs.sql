BEGIN;

CREATE TABLE sync_run (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id text NOT NULL,
    dataset_id text NOT NULL,
    tenant_id uuid REFERENCES tenant(id) ON DELETE RESTRICT,
    run_key text NOT NULL CHECK (run_key = btrim(run_key) AND run_key <> '' AND length(run_key) <= 200),
    request_hash text NOT NULL CHECK (request_hash ~ '^[a-f0-9]{64}$'),
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','retry_wait','succeeded','failed','dead_letter')),
    priority smallint NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 9),
    max_attempts smallint NOT NULL DEFAULT 3 CHECK (max_attempts BETWEEN 1 AND 10),
    stop_requested boolean NOT NULL DEFAULT false,
    coverage jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(coverage) = 'object'),
    input_count bigint NOT NULL DEFAULT 0 CHECK (input_count >= 0),
    accepted_count bigint NOT NULL DEFAULT 0 CHECK (accepted_count >= 0),
    rejected_count bigint NOT NULL DEFAULT 0 CHECK (rejected_count >= 0),
    ignored_count bigint NOT NULL DEFAULT 0 CHECK (ignored_count >= 0),
    duplicate_count bigint NOT NULL DEFAULT 0 CHECK (duplicate_count >= 0),
    published_count bigint NOT NULL DEFAULT 0 CHECK (published_count >= 0 AND published_count <= accepted_count),
    last_error_code text CHECK (last_error_code IS NULL OR last_error_code ~ '^[a-z][a-z0-9_.:-]{0,63}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    FOREIGN KEY (source_id, dataset_id) REFERENCES dataset(source_id, id) ON DELETE RESTRICT,
    UNIQUE NULLS NOT DISTINCT (source_id, dataset_id, tenant_id, run_key),
    UNIQUE (id, source_id, dataset_id, tenant_id),
    CHECK (finished_at IS NULL OR started_at IS NOT NULL)
);
CREATE INDEX idx_sync_run_queue ON sync_run(priority DESC, created_at, id) WHERE status IN ('queued','running','retry_wait');
CREATE INDEX idx_sync_run_dataset ON sync_run(source_id, dataset_id, tenant_id, created_at DESC);

CREATE TABLE sync_partition (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id uuid NOT NULL REFERENCES sync_run(id) ON DELETE CASCADE,
    partition_key text NOT NULL CHECK (partition_key = btrim(partition_key) AND partition_key <> '' AND length(partition_key) <= 512),
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','retry_wait','succeeded','failed','dead_letter')),
    attempts smallint NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at timestamptz NOT NULL DEFAULT now(),
    input_count bigint NOT NULL DEFAULT 0 CHECK (input_count >= 0),
    accepted_count bigint NOT NULL DEFAULT 0 CHECK (accepted_count >= 0),
    rejected_count bigint NOT NULL DEFAULT 0 CHECK (rejected_count >= 0),
    ignored_count bigint NOT NULL DEFAULT 0 CHECK (ignored_count >= 0),
    duplicate_count bigint NOT NULL DEFAULT 0 CHECK (duplicate_count >= 0),
    published_count bigint NOT NULL DEFAULT 0 CHECK (published_count >= 0 AND published_count <= accepted_count),
    last_http_status smallint CHECK (last_http_status IS NULL OR last_http_status BETWEEN 100 AND 599),
    last_error_code text CHECK (last_error_code IS NULL OR last_error_code ~ '^[a-z][a-z0-9_.:-]{0,63}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    UNIQUE (run_id, partition_key),
    UNIQUE (id, run_id),
    CHECK (finished_at IS NULL OR started_at IS NOT NULL)
);
CREATE INDEX idx_sync_partition_queue ON sync_partition(available_at, id) WHERE status IN ('queued','retry_wait','running');

CREATE TABLE sync_checkpoint (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id text NOT NULL,
    dataset_id text NOT NULL,
    tenant_id uuid REFERENCES tenant(id) ON DELETE RESTRICT,
    partition_key text NOT NULL CHECK (partition_key = btrim(partition_key) AND partition_key <> '' AND length(partition_key) <= 512),
    cursor jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(cursor) = 'object'),
    committed_run_id uuid NOT NULL REFERENCES sync_run(id) ON DELETE RESTRICT,
    committed_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE NULLS NOT DISTINCT (source_id, dataset_id, tenant_id, partition_key),
    FOREIGN KEY (source_id, dataset_id) REFERENCES dataset(source_id, id) ON DELETE RESTRICT
);

CREATE TABLE sync_partition_lease (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id text NOT NULL,
    dataset_id text NOT NULL,
    tenant_id uuid REFERENCES tenant(id) ON DELETE RESTRICT,
    partition_key text NOT NULL,
    partition_id uuid NOT NULL,
    worker_id text NOT NULL CHECK (worker_id = btrim(worker_id) AND worker_id <> '' AND length(worker_id) <= 128),
    heartbeat_at timestamptz NOT NULL DEFAULT now(),
    lease_expires_at timestamptz NOT NULL,
    UNIQUE NULLS NOT DISTINCT (source_id, dataset_id, tenant_id, partition_key),
    UNIQUE (partition_id),
    FOREIGN KEY (source_id, dataset_id) REFERENCES dataset(source_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (partition_id) REFERENCES sync_partition(id) ON DELETE CASCADE
);
CREATE INDEX idx_sync_lease_expiry ON sync_partition_lease(lease_expires_at);

CREATE TABLE sync_snapshot (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id text NOT NULL,
    dataset_id text NOT NULL,
    tenant_id uuid REFERENCES tenant(id) ON DELETE RESTRICT,
    run_id uuid NOT NULL UNIQUE REFERENCES sync_run(id) ON DELETE RESTRICT,
    is_current boolean NOT NULL DEFAULT false,
    coverage jsonb NOT NULL CHECK (jsonb_typeof(coverage) = 'object'),
    input_count bigint NOT NULL CHECK (input_count >= 0),
    accepted_count bigint NOT NULL CHECK (accepted_count >= 0),
    rejected_count bigint NOT NULL CHECK (rejected_count >= 0),
    ignored_count bigint NOT NULL CHECK (ignored_count >= 0),
    duplicate_count bigint NOT NULL CHECK (duplicate_count >= 0),
    published_count bigint NOT NULL CHECK (published_count >= 0 AND published_count <= accepted_count),
    published_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (source_id, dataset_id) REFERENCES dataset(source_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (run_id, source_id, dataset_id, tenant_id)
        REFERENCES sync_run(id, source_id, dataset_id, tenant_id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX idx_sync_snapshot_current
    ON sync_snapshot(source_id, dataset_id, tenant_id) NULLS NOT DISTINCT
    WHERE is_current;
CREATE INDEX idx_sync_snapshot_history ON sync_snapshot(source_id, dataset_id, tenant_id, published_at DESC);

DO $sync_rls$
DECLARE table_name text;
BEGIN
    FOREACH table_name IN ARRAY ARRAY['sync_run','sync_partition','sync_checkpoint','sync_partition_lease','sync_snapshot'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', table_name);
        IF table_name = 'sync_partition' THEN
            EXECUTE format(
                'CREATE POLICY %I ON %I FOR ALL TO recursos_app USING (
                    current_setting(''app.platform_admin'', true) = ''true'' OR EXISTS (
                        SELECT 1 FROM sync_run r WHERE r.id = sync_partition.run_id
                          AND r.tenant_id::text = ANY(string_to_array(COALESCE(current_setting(''app.tenant_ids'', true), ''''), '',''))
                    )
                ) WITH CHECK (
                    current_setting(''app.platform_admin'', true) = ''true'' OR EXISTS (
                        SELECT 1 FROM sync_run r WHERE r.id = sync_partition.run_id
                          AND r.tenant_id::text = ANY(string_to_array(COALESCE(current_setting(''app.tenant_ids'', true), ''''), '',''))
                    )
                )', table_name || '_worker_access', table_name);
        ELSE
            EXECUTE format(
                'CREATE POLICY %I ON %I FOR ALL TO recursos_app USING (
                    current_setting(''app.platform_admin'', true) = ''true'' OR
                    (tenant_id IS NOT NULL AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting(''app.tenant_ids'', true), ''''), '','')))
                ) WITH CHECK (
                    current_setting(''app.platform_admin'', true) = ''true'' OR
                    (tenant_id IS NOT NULL AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting(''app.tenant_ids'', true), ''''), '','')))
                )', table_name || '_worker_access', table_name);
        END IF;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO recursos_app', table_name);
    END LOOP;
END
$sync_rls$;

INSERT INTO schema_migrations (version) VALUES (5);

COMMIT;
