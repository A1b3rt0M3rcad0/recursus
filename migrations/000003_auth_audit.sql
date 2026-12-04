BEGIN;

DO $migration$
BEGIN
    CREATE ROLE recursos_app NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
EXCEPTION
    WHEN duplicate_object THEN NULL;
END
$migration$;
ALTER ROLE recursos_app NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;

GRANT USAGE ON SCHEMA public TO recursos_app;
GRANT SELECT ON schema_migrations TO recursos_app;
GRANT SELECT ON tenant TO recursos_app;

ALTER TABLE tenant ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_read_scope ON tenant
    FOR SELECT TO recursos_app
    USING (
        (
            current_setting('app.platform_admin', true) = 'true'
            OR id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
        )
        AND (
            COALESCE(current_setting('app.municipality_ibge', true), '') = ''
            OR municipality_ibge = current_setting('app.municipality_ibge', true)
        )
    );

CREATE TABLE audit_event (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    request_id text NOT NULL CHECK (request_id ~ '^[a-f0-9]{32}$'),
    transport text NOT NULL CHECK (transport IN ('rest', 'mcp')),
    actor_sub text CHECK (actor_sub IS NULL OR (length(actor_sub) BETWEEN 1 AND 255)),
    actor_type text CHECK (actor_type IS NULL OR actor_type IN ('user', 'service_account')),
    tenant_id uuid,
    action text NOT NULL CHECK (action ~ '^[a-z][a-z0-9_.:-]{0,63}$'),
    resource_type text CHECK (resource_type IS NULL OR resource_type ~ '^[a-z][a-z0-9_.:-]{0,63}$'),
    resource_id uuid,
    outcome text NOT NULL CHECK (outcome IN ('allowed', 'denied', 'error')),
    reason_code text NOT NULL CHECK (reason_code ~ '^[a-z][a-z0-9_.:-]{0,63}$')
);
CREATE INDEX idx_audit_event_request_id ON audit_event(request_id);
CREATE INDEX idx_audit_event_tenant_time ON audit_event(tenant_id, occurred_at DESC);
GRANT INSERT ON audit_event TO recursos_app;

INSERT INTO schema_migrations (version) VALUES (3);

COMMIT;
