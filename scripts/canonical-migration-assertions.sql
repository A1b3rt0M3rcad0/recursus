DO $assert$
DECLARE table_name text;
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 6 THEN
        RAISE EXCEPTION 'expected schema version 6';
    END IF;
    FOREACH table_name IN ARRAY ARRAY[
        'public_entity','author','author_mandate','amendment','amendment_author','allocation',
        'instrument','instrument_funding','accountability','document','document_link','canonical_revision'
    ] LOOP
        IF to_regclass(table_name) IS NULL THEN
            RAISE EXCEPTION 'missing canonical table %', table_name;
        END IF;
        IF NOT has_table_privilege('recursos_app', table_name, 'SELECT') OR
           NOT has_table_privilege('recursos_app', table_name, 'INSERT') THEN
            RAISE EXCEPTION 'application role lacks canonical privileges on %', table_name;
        END IF;
    END LOOP;
    IF has_table_privilege('recursos_app', 'canonical_revision', 'UPDATE') OR
       has_table_privilege('recursos_app', 'canonical_revision', 'DELETE') THEN
        RAISE EXCEPTION 'application role must not alter canonical history';
    END IF;
END
$assert$;

INSERT INTO public_entity (id,identity_namespace,external_key,jurisdiction,name)
VALUES ('44000000-0000-4000-8000-000000000001','gov:sc','entity-1','SC','R-009 synthetic beneficiary');
INSERT INTO author (id,identity_namespace,external_key,jurisdiction,kind,name) VALUES
 ('44000000-0000-4000-8000-000000000002','ale-sc','author-1','SC','person','R-009 synthetic author'),
 ('44000000-0000-4000-8000-000000000003','ale-sc','bench-1','SC','bench','R-009 synthetic bench'),
 ('44000000-0000-4000-8000-000000000005','ale-sc','official-42','SC','person','R-009 author in SC'),
 ('44000000-0000-4000-8000-000000000006','ale-sc','official-42','RS','person','R-009 author in RS');
INSERT INTO author_mandate (id,author_id,jurisdiction,start_year,end_year,party_namespace,party_external_key,party_label)
VALUES ('44000000-0000-4000-8000-000000000004','44000000-0000-4000-8000-000000000002','SC',2023,2026,'party:sc','party-1','R-009 historical party');
INSERT INTO amendment (id,origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,status,completeness)
VALUES
 ('44000000-0000-4000-8000-000000000010','state','SC',2025,'ale-sc','A-77','authorized','partial'),
 ('44000000-0000-4000-8000-000000000011','state','SC',2026,'ale-sc','A-77','unknown','unknown');
INSERT INTO amendment (id,origin_sphere,origin_jurisdiction,budget_year,code_namespace,provisional_key,status,completeness)
VALUES ('44000000-0000-4000-8000-000000000012','state','SC',2025,'ale-sc','candidate-1','proposed','partial');
DO $assert$
BEGIN
    BEGIN
        INSERT INTO amendment (origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,status)
        VALUES ('state','SC',2025,'ale-sc','A-77','unknown');
        RAISE EXCEPTION 'duplicate official identity was accepted';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO amendment (origin_sphere,origin_jurisdiction,budget_year,code_namespace,status)
        VALUES ('state','SC',2025,'ale-sc','unknown');
        RAISE EXCEPTION 'amendment without an official or provisional key was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END
$assert$;
INSERT INTO amendment_author (id,amendment_id,author_id,author_mandate_id,role) VALUES
 ('44000000-0000-4000-8000-000000000020','44000000-0000-4000-8000-000000000010','44000000-0000-4000-8000-000000000002','44000000-0000-4000-8000-000000000004','author'),
 ('44000000-0000-4000-8000-000000000021','44000000-0000-4000-8000-000000000010','44000000-0000-4000-8000-000000000003',NULL,'bench');
INSERT INTO allocation (id,amendment_id,identity_namespace,external_key,beneficiary_entity_id,territory_role,allocated_amount,status)
VALUES
 ('44000000-0000-4000-8000-000000000030','44000000-0000-4000-8000-000000000010','ale-sc','dest-1','44000000-0000-4000-8000-000000000001','beneficiary',300000,'allocated'),
 ('44000000-0000-4000-8000-000000000031','44000000-0000-4000-8000-000000000010','ale-sc','dest-2',NULL,'unknown',200000,'unknown');
INSERT INTO instrument (id,namespace,code,kind,status)
VALUES
 ('44000000-0000-4000-8000-000000000040','transferegov','instrument-1','convenio','active'),
 ('44000000-0000-4000-8000-000000000041','transferegov','instrument-no-amendment','transfer','unknown');
INSERT INTO document (id,origin_namespace,official_id,title,document_type)
VALUES ('44000000-0000-4000-8000-000000000050','diario-sc','doc-1','R-009 synthetic act','official-act');
DO $assert$
BEGIN
    BEGIN
        INSERT INTO document (origin_namespace,official_id,title,document_type,url)
        VALUES ('diario-sc','doc-private-credentials','R-009 rejected URL','official-act','https://service:secret@diario.example.gov/doc');
        RAISE EXCEPTION 'credential-bearing public document URL was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END
$assert$;
INSERT INTO instrument_funding (id,instrument_id,allocation_id,attributed_amount,evidence_document_id,status)
VALUES
 ('44000000-0000-4000-8000-000000000060','44000000-0000-4000-8000-000000000040','44000000-0000-4000-8000-000000000030',250000,'44000000-0000-4000-8000-000000000050','confirmed'),
 ('44000000-0000-4000-8000-000000000061','44000000-0000-4000-8000-000000000040','44000000-0000-4000-8000-000000000031',250000,NULL,'confirmed');
INSERT INTO accountability (id,instrument_id,cycle_key,due_at,status)
VALUES ('44000000-0000-4000-8000-000000000070','44000000-0000-4000-8000-000000000040','2025','2026-12-31','due');
INSERT INTO document_link (id,entity_type,entity_id,document_id,role)
VALUES ('44000000-0000-4000-8000-000000000080','accountability','44000000-0000-4000-8000-000000000070','44000000-0000-4000-8000-000000000050','submission');
INSERT INTO canonical_revision (id,entity_type,entity_id,version,change_kind,source_observation_id,snapshot)
VALUES ('44000000-0000-4000-8000-000000000090','amendment','44000000-0000-4000-8000-000000000010',1,'created','cccccccc-0000-4000-8000-cccccccccccc','{"budget_year":2025,"authorized_amount":null}');

DO $assert$
BEGIN
    IF (SELECT count(*) FROM author WHERE identity_namespace='ale-sc' AND external_key='official-42') <> 2 THEN
        RAISE EXCEPTION 'author identity must be scoped by jurisdiction';
    END IF;
    IF (SELECT count(*) FROM amendment WHERE origin_sphere='state' AND origin_jurisdiction='SC' AND code_namespace='ale-sc' AND official_code='A-77') <> 2 THEN
        RAISE EXCEPTION 'official code must be reusable in a different budget year';
    END IF;
    IF (SELECT authorized_amount FROM amendment WHERE id='44000000-0000-4000-8000-000000000010') IS NOT NULL OR
       (SELECT count(*) FROM amendment_author WHERE amendment_id='44000000-0000-4000-8000-000000000010') <> 2 OR
       (SELECT count(*) FROM allocation WHERE amendment_id='44000000-0000-4000-8000-000000000010') <> 2 OR
       (SELECT count(*) FROM instrument_funding WHERE instrument_id='44000000-0000-4000-8000-000000000040') <> 2 OR
       (SELECT sum(attributed_amount) FROM instrument_funding WHERE instrument_id='44000000-0000-4000-8000-000000000040') <> 500000 OR
       (SELECT count(*) FROM instrument_funding WHERE instrument_id='44000000-0000-4000-8000-000000000041') <> 0 OR
       (SELECT count(*) FROM document_link WHERE entity_type='accountability' AND entity_id='44000000-0000-4000-8000-000000000070') <> 1 OR
       (SELECT count(*) FROM canonical_revision WHERE entity_type='amendment' AND entity_id='44000000-0000-4000-8000-000000000010') <> 1 OR
       (SELECT source_observation_id FROM canonical_revision WHERE entity_type='amendment' AND entity_id='44000000-0000-4000-8000-000000000010' AND version=1) <> 'cccccccc-0000-4000-8000-cccccccccccc' THEN
        RAISE EXCEPTION 'canonical relations, null preservation, or non-duplicating funding assertion failed';
    END IF;
    BEGIN
        INSERT INTO allocation (amendment_id,identity_namespace,external_key,territory_role,allocated_amount,status)
        VALUES ('44000000-0000-4000-8000-000000000010','ale-sc','negative','unknown',-1,'unknown');
        RAISE EXCEPTION 'negative allocation amount was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END
$assert$;
