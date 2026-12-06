DO $assert$
DECLARE
    table_name text;
    guard_owner text;
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 11 THEN
        RAISE EXCEPTION 'expected schema version 11';
    END IF;
    FOREACH table_name IN ARRAY ARRAY[
        'external_reference','reconciliation','reconciliation_evidence','reconciliation_proposal',
        'reconciliation_decision','reconciliation_divergence','funding_project_link',
        'external_link_event','reconciliation_event','reconciliation_idempotency'
    ] LOOP
        IF to_regclass(table_name) IS NULL OR
           NOT (SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid=to_regclass(table_name)) OR
           NOT has_table_privilege('recursos_app', table_name, 'SELECT') OR
           NOT has_table_privilege('recursos_app', table_name, 'INSERT') OR
           has_table_privilege('recursos_app', table_name, 'DELETE') THEN
            RAISE EXCEPTION 'reconciliation table missing, unprotected or over-granted: %', table_name;
        END IF;
    END LOOP;
    IF has_table_privilege('recursos_app','allocation_link_totals','SELECT') OR
       has_table_privilege('recursos_app','allocation_link_totals','UPDATE') THEN
        RAISE EXCEPTION 'application role can access global allocation link totals';
    END IF;
    SELECT pg_get_userbyid(proowner) INTO guard_owner
      FROM pg_proc WHERE oid='enforce_funding_project_link_ceiling()'::regprocedure;
    IF guard_owner <> 'recursos_reconciliation_guard' OR
       NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname=guard_owner AND NOT rolcanlogin AND NOT rolsuper AND NOT rolbypassrls) THEN
        RAISE EXCEPTION 'allocation ceiling trigger is not owned by its restricted guard role';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_proc
         WHERE oid='enforce_reserved_allocation_ceiling()'::regprocedure
           AND prosecdef
           AND pg_get_userbyid(proowner)='recursos_reconciliation_guard'
    ) OR NOT EXISTS (
        SELECT 1 FROM pg_roles
         WHERE rolname='recursos_reconciliation_guard'
           AND NOT rolcanlogin AND NOT rolsuper AND NOT rolbypassrls
    ) OR NOT EXISTS (
        SELECT 1 FROM pg_trigger t JOIN pg_proc p ON p.oid=t.tgfoid
         WHERE t.tgname='allocation_link_ceiling_guard'
           AND p.proname='enforce_reserved_allocation_ceiling'
           AND NOT t.tgisinternal
    ) THEN
        RAISE EXCEPTION 'allocation reduction guard is missing or not owned by its restricted role';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_indexes WHERE indexname='uq_funding_project_link_pending_external_reference') THEN
        RAISE EXCEPTION 'pending external reference links are not unique';
    END IF;
END
$assert$;

INSERT INTO tenant(id,name) VALUES
 ('f0220000-0000-4000-8000-000000000001','R-022 synthetic tenant A'),
 ('f0220000-0000-4000-8000-000000000002','R-022 synthetic tenant B');
INSERT INTO amendment(id,origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,status,completeness)
VALUES ('f0220000-0000-4000-8000-000000000010','state','SC',2025,'r022-migration','A-1','authorized','complete');
INSERT INTO allocation(id,amendment_id,identity_namespace,external_key,territory_role,allocated_amount,status)
VALUES ('f0220000-0000-4000-8000-000000000020','f0220000-0000-4000-8000-000000000010',
        'r022-migration','allocation-a','beneficiary',100,'allocated');
INSERT INTO allocation_link_totals(allocation_id,active_amount)
VALUES ('f0220000-0000-4000-8000-000000000020',80);
DO $assert$
DECLARE constraint_name text;
BEGIN
    BEGIN
        UPDATE allocation SET allocated_amount=50
         WHERE id='f0220000-0000-4000-8000-000000000020';
        RAISE EXCEPTION 'allocation below active reservations was accepted';
    EXCEPTION WHEN check_violation THEN
        GET STACKED DIAGNOSTICS constraint_name = CONSTRAINT_NAME;
        IF constraint_name <> 'allocation_link_ceiling' THEN
            RAISE EXCEPTION 'unexpected allocation reduction constraint: %', constraint_name;
        END IF;
    END;
END
$assert$;
INSERT INTO external_reference(id,tenant_id,system,entity_type,external_id,snapshot_hash,created_by) VALUES
 ('f0220000-0000-4000-8000-000000000030','f0220000-0000-4000-8000-000000000001','congres','project','project-a',repeat('a',64),'migration-test'),
 ('f0220000-0000-4000-8000-000000000031','f0220000-0000-4000-8000-000000000002','congres','project','project-b',NULL,'migration-test');
INSERT INTO reconciliation(id,tenant_id,allocation_id,external_reference_id,state,rationale,created_by) VALUES
 ('f0220000-0000-4000-8000-000000000040','f0220000-0000-4000-8000-000000000001','f0220000-0000-4000-8000-000000000020',
  'f0220000-0000-4000-8000-000000000030','candidate','synthetic test','migration-test'),
 ('f0220000-0000-4000-8000-000000000041','f0220000-0000-4000-8000-000000000002','f0220000-0000-4000-8000-000000000020',
  'f0220000-0000-4000-8000-000000000031','candidate','synthetic test','migration-test');
INSERT INTO reconciliation(id,tenant_id,allocation_id,external_reference_id,state,rationale,created_by) VALUES
 ('f0220000-0000-4000-8000-000000000042','f0220000-0000-4000-8000-000000000001','f0220000-0000-4000-8000-000000000020',
  'f0220000-0000-4000-8000-000000000030','candidate','synthetic sibling test','migration-test');
INSERT INTO funding_project_link(id,tenant_id,allocation_id,external_reference_id,reconciliation_id,amount,state,expected_snapshot_hash,readback_snapshot_hash,readback_amount) VALUES
 ('f0220000-0000-4000-8000-000000000050','f0220000-0000-4000-8000-000000000001','f0220000-0000-4000-8000-000000000020',
  'f0220000-0000-4000-8000-000000000030','f0220000-0000-4000-8000-000000000040',10,'verified',repeat('a',64),repeat('a',64),10),
 ('f0220000-0000-4000-8000-000000000051','f0220000-0000-4000-8000-000000000001','f0220000-0000-4000-8000-000000000020',
  'f0220000-0000-4000-8000-000000000030','f0220000-0000-4000-8000-000000000042',10,'pending_external',repeat('a',64),NULL,NULL);
SET app.platform_admin = 'true';
DO $assert$
DECLARE constraint_name text;
BEGIN
    BEGIN
        UPDATE funding_project_link SET state='revoked',version=version+1,readback_snapshot_hash=repeat('a',64),readback_amount=0
         WHERE id='f0220000-0000-4000-8000-000000000050';
        RAISE EXCEPTION 'reversal with unchanged external snapshot was accepted';
    EXCEPTION WHEN check_violation THEN
        GET STACKED DIAGNOSTICS constraint_name = CONSTRAINT_NAME;
        IF constraint_name <> 'funding_project_link_reversal_snapshot_not_fresh' THEN
            RAISE EXCEPTION 'unexpected stale reversal constraint: %', constraint_name;
        END IF;
    END;
    BEGIN
        UPDATE funding_project_link SET state='revoked',version=version+1,readback_snapshot_hash=repeat('b',64),readback_amount=0
         WHERE id='f0220000-0000-4000-8000-000000000050';
        RAISE EXCEPTION 'reversal with pending sibling was accepted';
    EXCEPTION WHEN check_violation THEN
        GET STACKED DIAGNOSTICS constraint_name = CONSTRAINT_NAME;
        IF constraint_name <> 'funding_project_link_reversal_pending_sibling' THEN
            RAISE EXCEPTION 'unexpected pending sibling reversal constraint: %', constraint_name;
        END IF;
    END;
END
$assert$;

BEGIN;
SET ROLE recursos_app;
SELECT set_config('app.tenant_ids','f0220000-0000-4000-8000-000000000001',true);
SELECT set_config('app.platform_admin','false',true);
DO $assert$
BEGIN
    IF (SELECT count(*) FROM reconciliation) <> 2 OR
       EXISTS (SELECT 1 FROM reconciliation WHERE tenant_id='f0220000-0000-4000-8000-000000000002') THEN
        RAISE EXCEPTION 'reconciliation row-level security leaked another tenant';
    END IF;
    BEGIN
        INSERT INTO external_reference(tenant_id,system,entity_type,external_id,created_by)
        VALUES ('f0220000-0000-4000-8000-000000000002','congres','project','forged','migration-test');
        RAISE EXCEPTION 'cross-tenant external reference insert was accepted';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    BEGIN
        PERFORM 1 FROM allocation_link_totals;
        RAISE EXCEPTION 'application role read global allocation totals';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
END
$assert$;
RESET ROLE;
ROLLBACK;
