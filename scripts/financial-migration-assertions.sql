DO $assert$
DECLARE table_name text;
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 7 THEN
        RAISE EXCEPTION 'expected schema version 7';
    END IF;
    FOREACH table_name IN ARRAY ARRAY['financial_transfer','financial_event','financial_attribution','financial_coverage'] LOOP
        IF to_regclass(table_name) IS NULL OR
           NOT has_table_privilege('recursos_app', table_name, 'SELECT') OR
           NOT has_table_privilege('recursos_app', table_name, 'INSERT') OR
           has_table_privilege('recursos_app', table_name, 'UPDATE') OR
           has_table_privilege('recursos_app', table_name, 'DELETE') THEN
            RAISE EXCEPTION 'financial table missing or application grants are too broad: %', table_name;
        END IF;
    END LOOP;
END
$assert$;

INSERT INTO public_entity (id,identity_namespace,external_key,name) VALUES
 ('57000000-0000-4000-8000-000000000001','r010:entity','grantor','R-010 synthetic grantor'),
 ('57000000-0000-4000-8000-000000000002','r010:entity','recipient','R-010 synthetic recipient');
INSERT INTO amendment (id,origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,status,completeness)
VALUES ('57000000-0000-4000-8000-000000000010','state','SC',2025,'r010','R-010','authorized','complete');
INSERT INTO allocation (id,amendment_id,identity_namespace,external_key,territory_role,allocated_amount,status)
VALUES
 ('57000000-0000-4000-8000-000000000020','57000000-0000-4000-8000-000000000010','r010','allocation-a','beneficiary',100,'allocated'),
 ('57000000-0000-4000-8000-000000000021','57000000-0000-4000-8000-000000000010','r010','allocation-b','beneficiary',100,'allocated');
INSERT INTO instrument (id,namespace,code,kind,status)
VALUES ('57000000-0000-4000-8000-000000000030','r010','instrument-a','transfer','active');

INSERT INTO financial_transfer (id,namespace,external_key,instrument_id,sender_entity_id,receiver_entity_id,transfer_date,amount)
VALUES ('57000000-0000-4000-8000-000000000040','r010','transfer-original','57000000-0000-4000-8000-000000000030',
        '57000000-0000-4000-8000-000000000001','57000000-0000-4000-8000-000000000002','2025-12-01',100);
INSERT INTO financial_transfer (id,namespace,external_key,instrument_id,sender_entity_id,receiver_entity_id,transfer_date,amount,reverses_id)
VALUES ('57000000-0000-4000-8000-000000000041','r010','transfer-reversal','57000000-0000-4000-8000-000000000030',
        '57000000-0000-4000-8000-000000000002','57000000-0000-4000-8000-000000000001','2025-12-02',25,
        '57000000-0000-4000-8000-000000000040');

INSERT INTO financial_event (id,namespace,external_key,stage,phase,entity_id,instrument_id,event_date,amount)
VALUES ('57000000-0000-4000-8000-000000000050','r010','event-original','paid','local',
        '57000000-0000-4000-8000-000000000002','57000000-0000-4000-8000-000000000030','2025-12-01',100);
INSERT INTO financial_event (id,namespace,external_key,stage,phase,entity_id,instrument_id,event_date,amount,reverses_id)
VALUES ('57000000-0000-4000-8000-000000000051','r010','event-reversal','reversed','local',
        '57000000-0000-4000-8000-000000000002','57000000-0000-4000-8000-000000000030','2025-12-02',20,
        '57000000-0000-4000-8000-000000000050');

BEGIN;
INSERT INTO financial_attribution (event_id,allocation_id,amount)
VALUES ('57000000-0000-4000-8000-000000000050','57000000-0000-4000-8000-000000000020',100);
INSERT INTO financial_attribution (event_id,allocation_id,amount)
VALUES ('57000000-0000-4000-8000-000000000051','57000000-0000-4000-8000-000000000020',20);
COMMIT;

DO $assert$
BEGIN
    BEGIN
        INSERT INTO financial_event (namespace,external_key,stage,phase,amount)
        VALUES ('r010','negative','paid','local',-0.01);
        RAISE EXCEPTION 'negative financial amount was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO financial_event (namespace,external_key,stage,phase,amount,currency)
        VALUES ('r010','foreign-currency','paid','local',1,'USD');
        RAISE EXCEPTION 'non-BRL currency was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO financial_event (namespace,external_key,stage,phase,amount)
        VALUES ('r010','event-original','paid','local',1);
        RAISE EXCEPTION 'duplicate financial event identity was accepted';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO financial_event (namespace,external_key,stage,phase,amount)
        VALUES ('r010','missing-reversal-reference','reversed','local',1);
        RAISE EXCEPTION 'reversal without original event was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO financial_event (namespace,external_key,stage,phase,instrument_id,amount,reverses_id)
        VALUES ('r010','over-reversal','reversed','local','57000000-0000-4000-8000-000000000030',81,
                '57000000-0000-4000-8000-000000000050');
        RAISE EXCEPTION 'reversals above the remaining original amount were accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO financial_attribution (event_id,allocation_id,amount)
        VALUES ('57000000-0000-4000-8000-000000000050','57000000-0000-4000-8000-000000000021',1);
        RAISE EXCEPTION 'attributions above the event amount were accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        UPDATE financial_event SET amount=1 WHERE id='57000000-0000-4000-8000-000000000050';
        RAISE EXCEPTION 'financial events were mutable';
    EXCEPTION WHEN object_not_in_prerequisite_state THEN NULL;
    END;
END
$assert$;

DO $assert$
BEGIN
    IF (SELECT sum(CASE WHEN e.reverses_id IS NULL THEN a.amount ELSE -a.amount END)
        FROM financial_attribution a JOIN financial_event e ON e.id=a.event_id
        WHERE a.allocation_id='57000000-0000-4000-8000-000000000020') <> 80 OR
       EXISTS (SELECT 1 FROM financial_attribution a JOIN financial_event e ON e.id=a.event_id
               WHERE e.phase='local' AND e.stage='paid' AND a.allocation_id='57000000-0000-4000-8000-000000000021') THEN
        RAISE EXCEPTION 'financial reversal or explicit unattributed event assertion failed';
    END IF;
END
$assert$;
