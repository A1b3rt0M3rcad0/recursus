INSERT INTO municipality (ibge, uf, name) VALUES
    ('4305108', 'RS', 'Caxias do Sul');
INSERT INTO tenant (id, name, municipality_ibge) VALUES
    ('11111111-1111-4111-8111-111111111111', 'Tenant A', '4207304'),
    ('22222222-2222-4222-8222-222222222222', 'Tenant B', '4305108');

DO $assert$
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 3 THEN
        RAISE EXCEPTION 'expected schema version 3';
    END IF;
	IF NOT EXISTS (
		SELECT 1 FROM pg_roles
		WHERE rolname = 'recursos_app'
		  AND NOT rolcanlogin AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole
		  AND NOT rolreplication AND NOT rolbypassrls
	) THEN
		RAISE EXCEPTION 'application database role must be NOLOGIN and have no elevated role attributes';
    END IF;
    IF NOT has_table_privilege('recursos_app', 'audit_event', 'INSERT') OR
       has_table_privilege('recursos_app', 'audit_event', 'SELECT') THEN
        RAISE EXCEPTION 'application role must be insert-only for audit events';
    END IF;
END
$assert$;

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111,22222222-2222-4222-8222-222222222222', true);
SELECT set_config('app.platform_admin', 'false', true);
SELECT set_config('app.municipality_ibge', '4207304', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM tenant) <> 1 OR NOT EXISTS (
        SELECT 1 FROM tenant WHERE id = '11111111-1111-4111-8111-111111111111'
    ) THEN
        RAISE EXCEPTION 'tenant or municipality RLS scope was not enforced';
    END IF;
END
$assert$;
COMMIT;

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '11111111-1111-4111-8111-111111111111', true);
SELECT set_config('app.platform_admin', 'false', true);
SELECT set_config('app.municipality_ibge', '', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM tenant) <> 1 OR EXISTS (
        SELECT 1 FROM tenant WHERE id = '22222222-2222-4222-8222-222222222222'
    ) THEN
        RAISE EXCEPTION 'cross-tenant row-level security isolation failed';
    END IF;
END
$assert$;
COMMIT;

BEGIN;
SET LOCAL ROLE recursos_app;
SELECT set_config('app.tenant_ids', '', true);
SELECT set_config('app.platform_admin', 'true', true);
SELECT set_config('app.municipality_ibge', '', true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM tenant WHERE id IN (
        '11111111-1111-4111-8111-111111111111', '22222222-2222-4222-8222-222222222222'
    )) <> 2 THEN
        RAISE EXCEPTION 'explicit platform-admin scope was not applied';
    END IF;
END
$assert$;
INSERT INTO audit_event (request_id, transport, actor_sub, actor_type, tenant_id, action, resource_type, resource_id, outcome, reason_code)
VALUES ('0123456789abcdef0123456789abcdef', 'rest', 'migration-test', 'user',
        '11111111-1111-4111-8111-111111111111', 'tenant.read', 'tenant',
        '11111111-1111-4111-8111-111111111111', 'allowed', 'success');
COMMIT;

DO $assert$
BEGIN
    IF (SELECT count(*) FROM audit_event WHERE request_id = '0123456789abcdef0123456789abcdef') <> 1 THEN
        RAISE EXCEPTION 'audit event was not persisted';
    END IF;
END
$assert$;
