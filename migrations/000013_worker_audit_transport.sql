BEGIN;

ALTER TABLE audit_event DROP CONSTRAINT audit_event_transport_check;
ALTER TABLE audit_event
    ADD CONSTRAINT audit_event_transport_check CHECK (transport IN ('rest', 'mcp', 'worker'));

INSERT INTO schema_migrations (version) VALUES (13);

COMMIT;
