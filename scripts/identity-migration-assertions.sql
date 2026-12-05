DO $assert$
DECLARE table_name text;
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 9 THEN
        RAISE EXCEPTION 'expected schema version 9';
    END IF;
    FOREACH table_name IN ARRAY ARRAY[
        'identity_group','identity_group_member','identity_alias','identity_candidate',
        'identity_candidate_decision','assertion','identity_precedence_policy',
        'assertion_selection','identity_resolution_event','identity_assertion_conflict'
    ] LOOP
        IF to_regclass(table_name) IS NULL THEN
            RAISE EXCEPTION 'missing identity table %', table_name;
        END IF;
        IF NOT has_table_privilege('recursos_app', table_name, 'SELECT') OR
           NOT has_table_privilege('recursos_app', table_name, 'INSERT') THEN
            RAISE EXCEPTION 'application role lacks identity privileges on %', table_name;
        END IF;
    END LOOP;
    IF has_table_privilege('recursos_app', 'identity_alias', 'UPDATE') OR
       has_table_privilege('recursos_app', 'identity_alias', 'DELETE') OR
       has_table_privilege('recursos_app', 'assertion', 'UPDATE') OR
       has_table_privilege('recursos_app', 'assertion', 'DELETE') OR
       has_table_privilege('recursos_app', 'identity_resolution_event', 'UPDATE') OR
       has_table_privilege('recursos_app', 'identity_resolution_event', 'DELETE') OR
       has_table_privilege('recursos_app', 'identity_group_member', 'DELETE') THEN
        RAISE EXCEPTION 'identity evidence is immutable and groups must not be deleted';
    END IF;
    IF (SELECT count(*) FROM identity_group_member WHERE entity_type = 'amendment' AND entity_id = '44000000-0000-4000-8000-000000000010') <> 1 OR
       (SELECT count(*) FROM identity_group_summary WHERE entity_type = 'amendment' AND representative_entity_id = '44000000-0000-4000-8000-000000000010') <> 1 THEN
        RAISE EXCEPTION 'pre-existing canonical records were not backfilled into identity groups';
    END IF;
END
$assert$;

INSERT INTO data_source (id, name, scope, discovery_status, official_url, proposed_method)
VALUES
    ('CGU-FIXTURE', 'R-012 synthetic CGU', 'federal', 'P', 'https://example.invalid/cgu', 'manual smoke'),
    ('TCE-FIXTURE', 'R-012 synthetic TCE', 'state', 'P', 'https://example.invalid/tce', 'manual smoke');
INSERT INTO dataset
    (source_id, id, name, adapter_version, schema_version, auth_ref, coverage, pagination_type, cadence,
     manifest_keys, source_timezone, visibility, license)
VALUES
    ('CGU-FIXTURE', 'public-fixture', 'R-012 public fixture', 'r012-v1', 'r012-v1', 'none', '{}', 'manual', 'manual', '[]', 'UTC', 'public', 'synthetic'),
    ('TCE-FIXTURE', 'public-fixture', 'R-012 public fixture', 'r012-v1', 'r012-v1', 'none', '{}', 'manual', 'manual', '[]', 'UTC', 'public', 'synthetic');

INSERT INTO raw_artifact
    (id, source_id, dataset_id, visibility, municipality_ibge, external_key, content_sha256, storage_key, content_type, size_bytes, version, fetched_at)
VALUES
    ('91000000-0000-4000-8000-000000000001', 'CGU-FIXTURE', 'public-fixture', 'public', '', 'cgu-record', repeat('d',64), 'sha256/dd/dd/'||repeat('d',64), 'application/json', 10, 1, now()),
    ('91000000-0000-4000-8000-000000000002', 'TCE-FIXTURE', 'public-fixture', 'public', '', 'tce-record', repeat('e',64), 'sha256/ee/ee/'||repeat('e',64), 'application/json', 10, 1, now()),
    ('91000000-0000-4000-8000-000000000003', 'TCE-FIXTURE', 'public-fixture', 'public', '', 'tce-record-2', repeat('f',64), 'sha256/ff/ff/'||repeat('f',64), 'application/json', 10, 1, now());
INSERT INTO observation
    (id, artifact_id, source_id, dataset_id, visibility, municipality_ibge, external_key, observed_at, content_sha256,
     schema_version, mapping_version, entity_type, metadata, coverage, fields, version)
VALUES
    ('92000000-0000-4000-8000-000000000001', '91000000-0000-4000-8000-000000000001', 'CGU-FIXTURE', 'public-fixture', 'public', '', 'cgu-record', '2025-01-01T00:00:00Z', repeat('d',64), 'r012-v1', 'r012-v1', 'amendment', '{}', '{}', '{"identity_namespace":"CGU-FIXTURE","identity_external_key":"mirror-ref-00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":100.00}', 1),
    ('92000000-0000-4000-8000-000000000002', '91000000-0000-4000-8000-000000000002', 'TCE-FIXTURE', 'public-fixture', 'public', '', 'tce-record', '2025-01-01T00:00:00Z', repeat('e',64), 'r012-v1', 'r012-v1', 'amendment', '{}', '{}', '{"identity_namespace":"TCE-FIXTURE","identity_external_key":"00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":100.00}', 1),
    ('92000000-0000-4000-8000-000000000003', '91000000-0000-4000-8000-000000000003', 'TCE-FIXTURE', 'public-fixture', 'public', '', 'tce-record-2', '2025-01-01T00:00:00Z', repeat('f',64), 'r012-v1', 'r012-v1', 'amendment', '{}', '{}', '{"identity_namespace":"TCE-FIXTURE","identity_external_key":"00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":130.00}', 1);

INSERT INTO amendment
    (id, origin_sphere, origin_jurisdiction, budget_year, code_namespace, official_code, object_original, status, authorized_amount, completeness)
VALUES
    ('93000000-0000-4000-8000-000000000001', 'federal', 'SC', 2025, 'CGU-FIXTURE', '00042', 'Construção de UBS no bairro Centro', 'authorized', 100, 'complete'),
    ('93000000-0000-4000-8000-000000000002', 'federal', 'SC', 2025, 'TCE-FIXTURE', '00042', 'Construcao de UBS no bairro Centro', 'authorized', 100, 'complete'),
    ('93000000-0000-4000-8000-000000000003', 'federal', 'RS', 2025, 'CGU-FIXTURE', '00042', 'Construção de UBS no bairro Centro', 'authorized', 100, 'complete'),
    ('93000000-0000-4000-8000-000000000004', 'federal', 'SC', 2025, 'local-no-id', 'provisional-a', 'Construção de UBS no bairro Centro', 'proposed', 100, 'partial'),
    ('93000000-0000-4000-8000-000000000005', 'federal', 'SC', 2025, 'local-no-id', 'provisional-b', 'Construção de UBS no bairro Centro', 'proposed', 100, 'partial');

DO $assert$
BEGIN
    IF (SELECT count(*) FROM identity_group_member WHERE entity_type = 'amendment' AND entity_id IN (
        '93000000-0000-4000-8000-000000000001','93000000-0000-4000-8000-000000000002',
        '93000000-0000-4000-8000-000000000003','93000000-0000-4000-8000-000000000004',
        '93000000-0000-4000-8000-000000000005'
    )) <> 5 THEN
        RAISE EXCEPTION 'new canonical records must each receive an identity group';
    END IF;
    IF (SELECT count(DISTINCT identity_group_id) FROM identity_group_member WHERE entity_type = 'amendment' AND entity_id IN (
        '93000000-0000-4000-8000-000000000003','93000000-0000-4000-8000-000000000004','93000000-0000-4000-8000-000000000005'
    )) <> 3 THEN
        RAISE EXCEPTION 'different jurisdiction or text-only identifiers must remain distinct';
    END IF;
    IF (SELECT sum(authorized_amount) FROM amendment a JOIN identity_group_member m ON m.entity_type = 'amendment' AND m.entity_id = a.id
        WHERE m.is_representative AND a.id IN ('93000000-0000-4000-8000-000000000001','93000000-0000-4000-8000-000000000002')) <> 200 THEN
        RAISE EXCEPTION 'unmerged mirrors should remain two separately counted groups until evidence-backed resolution';
    END IF;
END
$assert$;

INSERT INTO identity_candidate (entity_type, left_entity_id, right_entity_id, reason_code, signals, created_by)
VALUES ('amendment','93000000-0000-4000-8000-000000000004','93000000-0000-4000-8000-000000000005','similar_object_text','["normalized_object"]','r012-migration-test');
INSERT INTO identity_alias (entity_type, entity_id, identity_namespace, external_key, jurisdiction, budget_year,
    evidence_observation_id, rationale, created_by)
VALUES ('amendment','93000000-0000-4000-8000-000000000001','CGU-FIXTURE','mirror-ref-00042','SC',2025,
    '92000000-0000-4000-8000-000000000001','Synthetic evidence links the mirrored identifier to the public canonical amendment.','r012-migration-test');
INSERT INTO assertion (id, entity_type, entity_id, field, source_id, source_record_key, observation_id, value, observed_at)
VALUES
    ('94000000-0000-4000-8000-000000000001','amendment','93000000-0000-4000-8000-000000000001','authorized_amount','CGU-FIXTURE','cgu-record','92000000-0000-4000-8000-000000000001','100.00','2025-01-01T00:00:00Z'),
    ('94000000-0000-4000-8000-000000000002','amendment','93000000-0000-4000-8000-000000000001','authorized_amount','TCE-FIXTURE','tce-record','92000000-0000-4000-8000-000000000002','100.00','2025-01-01T00:00:00Z');
INSERT INTO identity_precedence_policy
    (entity_type, field, policy_version, source_id, priority, effective_from, rationale, created_by)
VALUES
    ('amendment','authorized_amount',1,'CGU-FIXTURE',1,'2025-01-01T00:00:00Z','Primary budget authority in the synthetic fixture.','r012-migration-test'),
    ('amendment','authorized_amount',1,'TCE-FIXTURE',10,'2025-01-01T00:00:00Z','Secondary declaration in the synthetic fixture.','r012-migration-test');

DO $assert$
BEGIN
    IF (SELECT count(*) FROM identity_group_summary WHERE entity_type = 'amendment' AND member_count = 1) < 6 THEN
        RAISE EXCEPTION 'identity group summaries must expose distinct canonical representatives';
    END IF;
    IF (SELECT count(*) FROM assertion WHERE id IN ('94000000-0000-4000-8000-000000000001','94000000-0000-4000-8000-000000000002')) <> 2 OR
       (SELECT count(*) FROM identity_current_conflict WHERE left_assertion_id IN ('94000000-0000-4000-8000-000000000001','94000000-0000-4000-8000-000000000002')) <> 0 THEN
        RAISE EXCEPTION 'equal CGU/TCE assertions should preserve both facts without creating a conflict';
    END IF;
    IF (SELECT count(*) FROM identity_candidate WHERE reason_code = 'similar_object_text') <> 1 OR
       (SELECT count(*) FROM identity_group_member m1 JOIN identity_group_member m2 ON m1.entity_type = m2.entity_type AND m1.entity_id <> m2.entity_id
          WHERE m1.entity_type = 'amendment' AND m1.entity_id = '93000000-0000-4000-8000-000000000004'
            AND m2.entity_id = '93000000-0000-4000-8000-000000000005' AND m1.identity_group_id = m2.identity_group_id) <> 0 THEN
        RAISE EXCEPTION 'text similarity may create a candidate but must not merge records';
    END IF;
END
$assert$;

INSERT INTO assertion (id, entity_type, entity_id, field, source_id, source_record_key, observation_id, value, observed_at)
VALUES ('94000000-0000-4000-8000-000000000003','amendment','93000000-0000-4000-8000-000000000001',
    'authorized_amount','TCE-FIXTURE','tce-record-2','92000000-0000-4000-8000-000000000003','130.00','2025-01-01T00:00:00Z');

DO $assert$
BEGIN
    IF (SELECT count(*) FROM identity_current_conflict WHERE left_assertion_id IN (
        '94000000-0000-4000-8000-000000000002','94000000-0000-4000-8000-000000000003'
    ) OR right_assertion_id IN (
        '94000000-0000-4000-8000-000000000002','94000000-0000-4000-8000-000000000003'
    )) <> 2 THEN
        RAISE EXCEPTION 'different current records from the same source must retain their conflicting values';
    END IF;
END
$assert$;

DO $assert$
BEGIN
    BEGIN
        INSERT INTO identity_precedence_policy
            (entity_type, field, policy_version, source_id, priority, effective_from, rationale, created_by)
        VALUES ('amendment','authorized_amount',1,'CGU-FIXTURE',2,'2025-06-01T00:00:00Z',
            'Overlapping source interval must be rejected.','r012-migration-test');
        RAISE EXCEPTION 'overlapping precedence intervals must be rejected';
    EXCEPTION WHEN SQLSTATE '55000' THEN NULL;
    END;
    BEGIN
        INSERT INTO assertion
            (id, entity_type, entity_id, field, source_id, source_record_key, observation_id, value, observed_at)
        VALUES ('94000000-0000-4000-8000-000000000004','amendment','93000000-0000-4000-8000-000000000002',
            'authorized_amount','CGU-FIXTURE','cgu-record','92000000-0000-4000-8000-000000000001','999.00','2025-01-01T00:00:00Z');
        RAISE EXCEPTION 'an assertion value must match its public observation field';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END
$assert$;

INSERT INTO assertion_selection
    (request_id, entity_type, entity_id, field, version, assertion_id, policy_version, as_of, manual_override, rationale, selected_by)
VALUES
    ('0123456789abcdef0123456789abcdef','amendment','93000000-0000-4000-8000-000000000001',
     'authorized_amount',1,'94000000-0000-4000-8000-000000000001',1,now(),false,'Primary source selected.','r012-migration-test');

DO $assert$
BEGIN
    BEGIN
        INSERT INTO identity_precedence_policy
            (entity_type, field, policy_version, source_id, priority, effective_from, rationale, created_by)
        VALUES ('amendment','authorized_amount',1,'TCE-FIXTURE',20,'2025-07-01T00:00:00Z',
            'Used policy version must be sealed.','r012-migration-test');
        RAISE EXCEPTION 'a used precedence version must be immutable';
    EXCEPTION WHEN SQLSTATE '55000' THEN NULL;
    END;
END
$assert$;

DO $assert$
BEGIN
    BEGIN
        UPDATE assertion SET value = '999.00' WHERE id = '94000000-0000-4000-8000-000000000001';
        RAISE EXCEPTION 'assertion values must be append-only';
    EXCEPTION WHEN SQLSTATE '55000' THEN NULL;
    END;
    BEGIN
        UPDATE identity_candidate SET reason_code = 'tampered' WHERE reason_code = 'similar_object_text';
        RAISE EXCEPTION 'identity candidates must be append-only';
    EXCEPTION WHEN SQLSTATE '55000' THEN NULL;
    END;
    BEGIN
        INSERT INTO identity_alias (entity_type, entity_id, identity_namespace, external_key, evidence_observation_id, rationale, created_by)
        VALUES ('amendment','93000000-0000-4000-8000-000000000001','private-source','private-key',
            'aaaaaaaa-0000-4000-8000-aaaaaaaaaaaa','private evidence must be rejected','r012-migration-test');
        RAISE EXCEPTION 'private observation must not support a global identity alias';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO identity_alias (entity_type, entity_id, identity_namespace, external_key, jurisdiction, budget_year,
            evidence_observation_id, rationale, created_by)
        VALUES ('amendment','93000000-0000-4000-8000-000000000001','CGU-FIXTURE','forged-key','SC',2025,
            '92000000-0000-4000-8000-000000000001','mismatched evidence must be rejected','r012-migration-test');
        RAISE EXCEPTION 'public observation must prove the scoped alias';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END
$assert$;
