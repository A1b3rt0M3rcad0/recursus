BEGIN;

ALTER TABLE document_link DROP CONSTRAINT document_link_entity_type_check;
ALTER TABLE document_link
    ADD CONSTRAINT document_link_entity_type_check
    CHECK (entity_type IN ('amendment','allocation','instrument','accountability','transfer','financial_event'));

INSERT INTO schema_migrations (version) VALUES (14);

COMMIT;
