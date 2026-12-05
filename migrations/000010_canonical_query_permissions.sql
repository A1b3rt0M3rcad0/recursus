BEGIN;

GRANT SELECT ON municipality TO recursos_app;

INSERT INTO schema_migrations (version) VALUES (10);

COMMIT;
