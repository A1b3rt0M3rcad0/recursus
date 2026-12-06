BEGIN;
SET LOCAL ROLE recursos_app;
INSERT INTO audit_event
    (request_id, transport, actor_sub, actor_type, tenant_id, action, resource_type, resource_id, outcome, reason_code)
VALUES
    ('1234567890abcdef1234567890abcdef', 'worker', 'recursus-fed01-worker', 'service_account',
     '11111111-1111-4111-8111-111111111111', 'source.fed01_import', 'raw_artifact',
     '12345678-1234-4234-8234-123456789012', 'allowed', 'success');
COMMIT;

DO $assert$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'audit_event'::regclass AND conname = 'audit_event_transport_check'
          AND pg_get_constraintdef(oid) LIKE '%worker%'
    ) OR NOT EXISTS (
        SELECT 1 FROM audit_event
        WHERE request_id = '1234567890abcdef1234567890abcdef' AND transport = 'worker'
          AND actor_type = 'service_account' AND action = 'source.fed01_import'
    ) THEN
        RAISE EXCEPTION 'worker audit transport was not accepted and persisted';
    END IF;
END
$assert$;
