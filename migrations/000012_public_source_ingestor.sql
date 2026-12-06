BEGIN;

DROP POLICY raw_artifact_tenant_insert ON raw_artifact;
CREATE POLICY raw_artifact_tenant_insert ON raw_artifact
    FOR INSERT TO recursos_app
    WITH CHECK (
        (COALESCE(current_setting('app.municipality_ibge', true), '') = ''
         OR municipality_ibge = current_setting('app.municipality_ibge', true))
        AND (
            (visibility = 'private' AND tenant_id IS NOT NULL AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ',')))
            OR (visibility = 'public' AND tenant_id IS NULL
                AND (current_setting('app.platform_admin', true) = 'true'
                     OR current_setting('app.public_source_ingestor', true) = 'true'))
        )
    );

DROP POLICY observation_tenant_insert ON observation;
CREATE POLICY observation_tenant_insert ON observation
    FOR INSERT TO recursos_app
    WITH CHECK (
        (COALESCE(current_setting('app.municipality_ibge', true), '') = ''
         OR municipality_ibge = current_setting('app.municipality_ibge', true))
        AND (
            (visibility = 'private' AND tenant_id IS NOT NULL AND tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ',')))
            OR (visibility = 'public' AND tenant_id IS NULL
                AND (current_setting('app.platform_admin', true) = 'true'
                     OR current_setting('app.public_source_ingestor', true) = 'true'))
        )
    );

INSERT INTO schema_migrations (version) VALUES (12);

COMMIT;
