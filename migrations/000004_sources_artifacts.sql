BEGIN;

CREATE TABLE data_source (
    id text PRIMARY KEY CHECK (id ~ '^[A-Z0-9][A-Z0-9._-]{0,63}$'),
    name text NOT NULL CHECK (name = btrim(name) AND name <> '' AND length(name) <= 200),
    scope text NOT NULL CHECK (scope IN ('reference','federal','state','municipal','all_sc')),
    discovery_status text NOT NULL CHECK (discovery_status ~ '^[DPI](/[DPI])*$'),
    official_url text NOT NULL CHECK (official_url ~ '^https?://[^/?#]+[^?#]*$'),
    proposed_method text NOT NULL CHECK (proposed_method = btrim(proposed_method) AND proposed_method <> '' AND length(proposed_method) <= 80),
    license text CHECK (license IS NULL OR (license = btrim(license) AND length(license) <= 200)),
    adapter_verified boolean NOT NULL DEFAULT false,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE dataset (
    source_id text NOT NULL REFERENCES data_source(id) ON DELETE RESTRICT,
    id text NOT NULL CHECK (id ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$'),
    name text NOT NULL CHECK (name = btrim(name) AND name <> '' AND length(name) <= 200),
    adapter_version text NOT NULL CHECK (adapter_version = btrim(adapter_version) AND adapter_version <> '' AND length(adapter_version) <= 80),
    schema_version text NOT NULL CHECK (schema_version = btrim(schema_version) AND schema_version <> '' AND length(schema_version) <= 80),
    auth_ref text NOT NULL CHECK (auth_ref = 'none' OR auth_ref ~ '^ref:[A-Za-z0-9][A-Za-z0-9._/-]{0,200}$'),
    coverage jsonb NOT NULL CHECK (jsonb_typeof(coverage) = 'object'),
    pagination_type text NOT NULL CHECK (pagination_type IN ('none','offset','page','cursor','link','manual','unknown')),
    cadence text NOT NULL CHECK (cadence IN ('manual','daily','weekly','monthly','on_publication','unknown')),
    manifest_keys jsonb NOT NULL CHECK (jsonb_typeof(manifest_keys) = 'array'),
    source_timezone text NOT NULL CHECK (source_timezone = btrim(source_timezone) AND source_timezone <> '' AND length(source_timezone) <= 64),
    visibility text NOT NULL CHECK (visibility IN ('public','private')),
    license text NOT NULL CHECK (license = btrim(license) AND license <> '' AND length(license) <= 200),
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, id)
);

CREATE TABLE raw_artifact (
    id uuid PRIMARY KEY,
    source_id text NOT NULL,
    dataset_id text NOT NULL,
    tenant_id uuid REFERENCES tenant(id) ON DELETE RESTRICT,
    visibility text NOT NULL CHECK (visibility IN ('public','private')),
    municipality_ibge text NOT NULL DEFAULT '' CHECK (municipality_ibge = '' OR municipality_ibge ~ '^[0-9]{7}$'),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> '' AND length(external_key) <= 512),
    content_sha256 text NOT NULL CHECK (content_sha256 ~ '^[a-f0-9]{64}$'),
    storage_key text NOT NULL CHECK (storage_key ~ '^sha256/[a-f0-9]{2}/[a-f0-9]{2}/[a-f0-9]{64}$'),
    content_type text NOT NULL CHECK (content_type = btrim(content_type) AND content_type <> '' AND length(content_type) <= 127),
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    source_url text CHECK (source_url IS NULL OR source_url ~ '^https?://[^/?#]+[^?#]*$'),
    source_version text CHECK (source_version IS NULL OR (source_version = btrim(source_version) AND length(source_version) <= 200)),
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata) = 'object'),
    version integer NOT NULL CHECK (version > 0),
    fetched_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (source_id, dataset_id) REFERENCES dataset(source_id, id) ON DELETE RESTRICT,
    CHECK (storage_key = 'sha256/' || substr(content_sha256, 1, 2) || '/' || substr(content_sha256, 3, 2) || '/' || content_sha256),
    UNIQUE NULLS NOT DISTINCT (source_id, dataset_id, tenant_id, external_key, content_sha256),
    UNIQUE (id, source_id, dataset_id, tenant_id, visibility, external_key, content_sha256, municipality_ibge),
    UNIQUE (id, source_id, dataset_id, visibility, external_key, content_sha256, municipality_ibge),
    CHECK ((visibility = 'public' AND tenant_id IS NULL) OR (visibility = 'private' AND tenant_id IS NOT NULL))
);
CREATE INDEX idx_raw_artifact_tenant_source ON raw_artifact(tenant_id, source_id, dataset_id, fetched_at DESC);
CREATE INDEX idx_raw_artifact_sha256 ON raw_artifact(content_sha256);

CREATE TABLE observation (
    id uuid PRIMARY KEY,
    artifact_id uuid NOT NULL,
    source_id text NOT NULL,
    dataset_id text NOT NULL,
    tenant_id uuid REFERENCES tenant(id) ON DELETE RESTRICT,
    visibility text NOT NULL CHECK (visibility IN ('public','private')),
    municipality_ibge text NOT NULL DEFAULT '' CHECK (municipality_ibge = '' OR municipality_ibge ~ '^[0-9]{7}$'),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> '' AND length(external_key) <= 512),
    observed_at timestamptz NOT NULL,
    content_sha256 text NOT NULL CHECK (content_sha256 ~ '^[a-f0-9]{64}$'),
    schema_version text NOT NULL CHECK (schema_version = btrim(schema_version) AND schema_version <> '' AND length(schema_version) <= 80),
    mapping_version text NOT NULL CHECK (mapping_version = btrim(mapping_version) AND mapping_version <> '' AND length(mapping_version) <= 80),
    entity_type text NOT NULL CHECK (entity_type IN ('amendment','allocation','instrument','transfer','financial_event','accountability','document','administrative_observation')),
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata) = 'object'),
    coverage jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(coverage) = 'object'),
    fields jsonb NOT NULL CHECK (jsonb_typeof(fields) = 'object'),
    locator jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(locator) = 'object'),
    version integer NOT NULL CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (artifact_id, source_id, dataset_id, visibility, external_key, content_sha256, municipality_ibge)
        REFERENCES raw_artifact(id, source_id, dataset_id, visibility, external_key, content_sha256, municipality_ibge) ON DELETE RESTRICT,
    FOREIGN KEY (artifact_id, source_id, dataset_id, tenant_id, visibility, external_key, content_sha256, municipality_ibge)
        REFERENCES raw_artifact(id, source_id, dataset_id, tenant_id, visibility, external_key, content_sha256, municipality_ibge) ON DELETE RESTRICT,
    UNIQUE (artifact_id, mapping_version),
    UNIQUE NULLS NOT DISTINCT (source_id, dataset_id, tenant_id, external_key, content_sha256, mapping_version),
    CHECK ((visibility = 'public' AND tenant_id IS NULL) OR (visibility = 'private' AND tenant_id IS NOT NULL)),
    CHECK (
        municipality_ibge = COALESCE(NULLIF(fields->>'municipality_ibge', ''), NULLIF(fields->>'municipality_ibge_code', ''), '')
        AND NOT (fields ? 'municipality_ibge' AND fields ? 'municipality_ibge_code'
                 AND fields->>'municipality_ibge' IS DISTINCT FROM fields->>'municipality_ibge_code')
        AND (NOT (fields ? 'municipality_ibge') OR
             (jsonb_typeof(fields->'municipality_ibge') = 'string' AND fields->>'municipality_ibge' ~ '^[0-9]{7}$'))
        AND (NOT (fields ? 'municipality_ibge_code') OR
             (jsonb_typeof(fields->'municipality_ibge_code') = 'string' AND fields->>'municipality_ibge_code' ~ '^[0-9]{7}$'))
    )
);
CREATE INDEX idx_observation_tenant_source ON observation(tenant_id, source_id, dataset_id, observed_at DESC);
CREATE INDEX idx_observation_external_key ON observation(source_id, dataset_id, external_key, version DESC);

ALTER TABLE raw_artifact ENABLE ROW LEVEL SECURITY;
ALTER TABLE raw_artifact FORCE ROW LEVEL SECURITY;
CREATE POLICY raw_artifact_tenant_visibility ON raw_artifact
    FOR SELECT TO recursos_app
    USING (
        (COALESCE(current_setting('app.municipality_ibge', true), '') = ''
         OR municipality_ibge = current_setting('app.municipality_ibge', true))
        AND (
            visibility = 'public'
            OR current_setting('app.platform_admin', true) = 'true'
            OR tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
        )
    );
CREATE POLICY raw_artifact_tenant_insert ON raw_artifact
    FOR INSERT TO recursos_app
    WITH CHECK (
        (COALESCE(current_setting('app.municipality_ibge', true), '') = ''
         OR municipality_ibge = current_setting('app.municipality_ibge', true))
        AND (
            (visibility = 'private' AND tenant_id IS NOT NULL AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ',')))
            OR (visibility = 'public' AND tenant_id IS NULL AND current_setting('app.platform_admin', true) = 'true')
        )
    );

ALTER TABLE observation ENABLE ROW LEVEL SECURITY;
ALTER TABLE observation FORCE ROW LEVEL SECURITY;
CREATE POLICY observation_tenant_visibility ON observation
    FOR SELECT TO recursos_app
    USING (
        (COALESCE(current_setting('app.municipality_ibge', true), '') = ''
         OR municipality_ibge = current_setting('app.municipality_ibge', true))
        AND (
            visibility = 'public'
            OR current_setting('app.platform_admin', true) = 'true'
            OR tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
        )
    );
CREATE POLICY observation_tenant_insert ON observation
    FOR INSERT TO recursos_app
    WITH CHECK (
        (COALESCE(current_setting('app.municipality_ibge', true), '') = ''
         OR municipality_ibge = current_setting('app.municipality_ibge', true))
        AND (
            (visibility = 'private' AND tenant_id IS NOT NULL AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ',')))
            OR (visibility = 'public' AND tenant_id IS NULL AND current_setting('app.platform_admin', true) = 'true')
        )
    );

GRANT SELECT, INSERT ON data_source, dataset TO recursos_app;
GRANT SELECT, INSERT ON raw_artifact, observation TO recursos_app;

INSERT INTO schema_migrations (version) VALUES (4);

COMMIT;
