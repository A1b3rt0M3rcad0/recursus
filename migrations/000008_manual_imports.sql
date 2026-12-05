BEGIN;

ALTER TABLE raw_artifact
    ADD CONSTRAINT raw_artifact_manual_import_scope_key
    UNIQUE (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge);
ALTER TABLE raw_artifact
    ADD CONSTRAINT raw_artifact_manual_import_dataset_key
    UNIQUE (id, source_id, dataset_id, visibility, municipality_ibge);

CREATE TABLE manual_import (
    id uuid PRIMARY KEY,
    artifact_id uuid NOT NULL,
    source_id text NOT NULL,
    dataset_id text NOT NULL,
    tenant_id uuid REFERENCES tenant(id) ON DELETE RESTRICT,
    visibility text NOT NULL CHECK (visibility IN ('public','private')),
    municipality_ibge text NOT NULL DEFAULT '' CHECK (municipality_ibge = '' OR municipality_ibge ~ '^[0-9]{7}$'),
    mapping_version text NOT NULL CHECK (mapping_version = btrim(mapping_version) AND mapping_version <> '' AND length(mapping_version) <= 80),
    schema_version text NOT NULL CHECK (schema_version = btrim(schema_version) AND schema_version <> '' AND length(schema_version) <= 80),
    entity_type text NOT NULL CHECK (entity_type IN ('amendment','allocation','instrument','transfer','financial_event','accountability','document','administrative_observation')),
    config_sha256 text NOT NULL CHECK (config_sha256 ~ '^[a-f0-9]{64}$'),
    parser_config jsonb NOT NULL CHECK (jsonb_typeof(parser_config) = 'object'),
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata) = 'object'),
    coverage jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(coverage) = 'object'),
    report jsonb NOT NULL CHECK (jsonb_typeof(report) = 'object'),
    status text NOT NULL DEFAULT 'previewed' CHECK (status IN ('previewed','committed')),
    input_count integer NOT NULL CHECK (input_count BETWEEN 1 AND 10000),
    accepted_count integer NOT NULL CHECK (accepted_count >= 0),
    rejected_count integer NOT NULL CHECK (rejected_count >= 0),
    ignored_count integer NOT NULL CHECK (ignored_count >= 0),
    duplicate_count integer NOT NULL CHECK (duplicate_count BETWEEN 0 AND ignored_count),
    published_count integer NOT NULL DEFAULT 0 CHECK (published_count BETWEEN 0 AND accepted_count),
    created_at timestamptz NOT NULL DEFAULT now(),
    committed_at timestamptz,
    FOREIGN KEY (artifact_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge)
        REFERENCES raw_artifact(id, source_id, dataset_id, tenant_id, visibility, municipality_ibge) ON DELETE RESTRICT,
    FOREIGN KEY (artifact_id, source_id, dataset_id, visibility, municipality_ibge)
        REFERENCES raw_artifact(id, source_id, dataset_id, visibility, municipality_ibge) ON DELETE RESTRICT,
    UNIQUE (artifact_id, mapping_version),
    UNIQUE (id, source_id, dataset_id, tenant_id, visibility, municipality_ibge),
    UNIQUE (id, source_id, dataset_id, visibility, municipality_ibge),
    CHECK (input_count = accepted_count + rejected_count + ignored_count),
    CHECK ((visibility = 'public' AND tenant_id IS NULL) OR (visibility = 'private' AND tenant_id IS NOT NULL)),
    CHECK (
        (status = 'previewed' AND published_count = 0 AND committed_at IS NULL)
        OR (status = 'committed' AND committed_at IS NOT NULL AND published_count = accepted_count)
    ),
    CHECK (
        report ?& ARRAY['input_count','accepted_count','rejected_count','ignored_count','duplicate_count','published_count']
        AND jsonb_typeof(report->'input_count') = 'number'
        AND jsonb_typeof(report->'accepted_count') = 'number'
        AND jsonb_typeof(report->'rejected_count') = 'number'
        AND jsonb_typeof(report->'ignored_count') = 'number'
        AND jsonb_typeof(report->'duplicate_count') = 'number'
        AND jsonb_typeof(report->'published_count') = 'number'
        AND report->>'input_count' = input_count::text
        AND report->>'accepted_count' = accepted_count::text
        AND report->>'rejected_count' = rejected_count::text
        AND report->>'ignored_count' = ignored_count::text
        AND report->>'duplicate_count' = duplicate_count::text
        AND report->>'published_count' = published_count::text
    )
);
CREATE INDEX idx_manual_import_tenant_created ON manual_import(tenant_id, created_at DESC);

CREATE TABLE manual_import_row (
    import_id uuid NOT NULL,
    source_id text NOT NULL,
    dataset_id text NOT NULL,
    tenant_id uuid REFERENCES tenant(id) ON DELETE RESTRICT,
    visibility text NOT NULL CHECK (visibility IN ('public','private')),
    row_number integer NOT NULL CHECK (row_number > 0),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> '' AND length(external_key) <= 512),
    observed_at timestamptz,
    municipality_ibge text NOT NULL DEFAULT '' CHECK (municipality_ibge = '' OR municipality_ibge ~ '^[0-9]{7}$'),
    status text NOT NULL CHECK (status IN ('accepted','rejected','duplicate')),
    error_codes jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(error_codes) = 'array'),
    fields jsonb CHECK (fields IS NULL OR jsonb_typeof(fields) = 'object'),
    PRIMARY KEY (import_id, row_number),
    FOREIGN KEY (import_id, source_id, dataset_id, tenant_id, visibility, municipality_ibge)
        REFERENCES manual_import(id, source_id, dataset_id, tenant_id, visibility, municipality_ibge) ON DELETE RESTRICT,
    FOREIGN KEY (import_id, source_id, dataset_id, visibility, municipality_ibge)
        REFERENCES manual_import(id, source_id, dataset_id, visibility, municipality_ibge) ON DELETE RESTRICT,
    CHECK (
        (status = 'accepted' AND observed_at IS NOT NULL AND fields IS NOT NULL AND error_codes = '[]'::jsonb)
        OR (status <> 'accepted' AND jsonb_array_length(error_codes) > 0 AND fields IS NULL)
    ),
    CHECK (
        status <> 'accepted' OR
        (
            COALESCE(fields->>'municipality_ibge', municipality_ibge) = municipality_ibge
            AND COALESCE(fields->>'municipality_ibge_code', municipality_ibge) = municipality_ibge
        )
    ),
    CHECK ((visibility = 'public' AND tenant_id IS NULL) OR (visibility = 'private' AND tenant_id IS NOT NULL))
);
CREATE INDEX idx_manual_import_row_accepted ON manual_import_row(import_id, row_number) WHERE status = 'accepted';

ALTER TABLE manual_import ENABLE ROW LEVEL SECURITY;
ALTER TABLE manual_import FORCE ROW LEVEL SECURITY;
CREATE POLICY manual_import_tenant_visibility ON manual_import
    FOR SELECT TO recursos_app
    USING (
        (COALESCE(current_setting('app.municipality_ibge', true), '') = ''
         OR municipality_ibge = current_setting('app.municipality_ibge', true))
        AND (
            current_setting('app.platform_admin', true) = 'true'
            OR visibility = 'private'
               AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
        )
    );
CREATE POLICY manual_import_tenant_insert ON manual_import
    FOR INSERT TO recursos_app
    WITH CHECK (
        (
            (visibility = 'private' AND tenant_id IS NOT NULL
             AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ',')))
            OR (visibility = 'public' AND tenant_id IS NULL AND current_setting('app.platform_admin', true) = 'true')
        )
        AND (
            COALESCE(current_setting('app.municipality_ibge', true), '') = ''
            OR municipality_ibge = current_setting('app.municipality_ibge', true)
        )
    );
CREATE POLICY manual_import_tenant_update ON manual_import
    FOR UPDATE TO recursos_app
    USING (
        (
            current_setting('app.platform_admin', true) = 'true'
            OR visibility = 'private' AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
        )
        AND (
            COALESCE(current_setting('app.municipality_ibge', true), '') = ''
            OR municipality_ibge = current_setting('app.municipality_ibge', true)
        )
    )
    WITH CHECK (
        (
            current_setting('app.platform_admin', true) = 'true'
            OR visibility = 'private' AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
        )
        AND (
            COALESCE(current_setting('app.municipality_ibge', true), '') = ''
            OR municipality_ibge = current_setting('app.municipality_ibge', true)
        )
    );

ALTER TABLE manual_import_row ENABLE ROW LEVEL SECURITY;
ALTER TABLE manual_import_row FORCE ROW LEVEL SECURITY;
CREATE POLICY manual_import_row_tenant_visibility ON manual_import_row
    FOR SELECT TO recursos_app
    USING (
        (
            current_setting('app.platform_admin', true) = 'true'
            OR visibility = 'private' AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
        )
        AND (
            COALESCE(current_setting('app.municipality_ibge', true), '') = ''
            OR municipality_ibge = current_setting('app.municipality_ibge', true)
        )
    );
CREATE POLICY manual_import_row_tenant_insert ON manual_import_row
    FOR INSERT TO recursos_app
    WITH CHECK (
        (
            current_setting('app.platform_admin', true) = 'true'
            OR visibility = 'private' AND tenant_id IS NOT NULL
               AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
        )
        AND (
            COALESCE(current_setting('app.municipality_ibge', true), '') = ''
            OR municipality_ibge = current_setting('app.municipality_ibge', true)
        )
        AND EXISTS (
            SELECT 1 FROM manual_import i
            WHERE i.id = manual_import_row.import_id
              AND i.municipality_ibge = manual_import_row.municipality_ibge
        )
    );

CREATE FUNCTION guard_manual_import_write() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'manual imports cannot be deleted'
            USING ERRCODE = '55000';
    END IF;
    IF OLD.status <> 'previewed' OR NEW.status <> 'committed'
       OR NEW.id IS DISTINCT FROM OLD.id
       OR NEW.artifact_id IS DISTINCT FROM OLD.artifact_id
       OR NEW.source_id IS DISTINCT FROM OLD.source_id
       OR NEW.dataset_id IS DISTINCT FROM OLD.dataset_id
       OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id
       OR NEW.visibility IS DISTINCT FROM OLD.visibility
       OR NEW.municipality_ibge IS DISTINCT FROM OLD.municipality_ibge
       OR NEW.mapping_version IS DISTINCT FROM OLD.mapping_version
       OR NEW.schema_version IS DISTINCT FROM OLD.schema_version
       OR NEW.entity_type IS DISTINCT FROM OLD.entity_type
       OR NEW.config_sha256 IS DISTINCT FROM OLD.config_sha256
       OR NEW.parser_config IS DISTINCT FROM OLD.parser_config
       OR NEW.metadata IS DISTINCT FROM OLD.metadata
       OR NEW.coverage IS DISTINCT FROM OLD.coverage
       OR NEW.input_count IS DISTINCT FROM OLD.input_count
       OR NEW.accepted_count IS DISTINCT FROM OLD.accepted_count
       OR NEW.rejected_count IS DISTINCT FROM OLD.rejected_count
       OR NEW.ignored_count IS DISTINCT FROM OLD.ignored_count
       OR NEW.duplicate_count IS DISTINCT FROM OLD.duplicate_count
       OR NEW.created_at IS DISTINCT FROM OLD.created_at
       OR NEW.committed_at IS NULL
       OR NEW.published_count <> NEW.accepted_count
       OR (NEW.report - 'published_count') IS DISTINCT FROM (OLD.report - 'published_count') THEN
        RAISE EXCEPTION 'manual imports are immutable after preview; commit the preview once'
            USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER manual_import_write_guard
BEFORE UPDATE OR DELETE ON manual_import
FOR EACH ROW EXECUTE FUNCTION guard_manual_import_write();

CREATE FUNCTION guard_manual_import_row_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    parent_status text;
BEGIN
	IF TG_OP = 'INSERT' THEN
	    SELECT status INTO parent_status FROM manual_import WHERE id = NEW.import_id FOR SHARE;
	    IF parent_status IS DISTINCT FROM 'previewed' THEN
	        RAISE EXCEPTION 'manual import rows can only be added before commit'
	            USING ERRCODE = '55000';
	    END IF;
	    RETURN NEW;
	END IF;
    RAISE EXCEPTION 'manual import rows are immutable'
        USING ERRCODE = '55000';
END;
$$;
CREATE TRIGGER manual_import_row_write_guard
BEFORE INSERT OR UPDATE OR DELETE ON manual_import_row
FOR EACH ROW EXECUTE FUNCTION guard_manual_import_row_write();

GRANT SELECT, INSERT, UPDATE ON manual_import TO recursos_app;
GRANT SELECT, INSERT ON manual_import_row TO recursos_app;

INSERT INTO schema_migrations (version) VALUES (8);

COMMIT;
