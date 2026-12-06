INSERT INTO tenant(id,name) VALUES
    ('f0221000-0000-4000-8000-000000000001','R-022 synthetic tenant A'),
    ('f0221000-0000-4000-8000-000000000002','R-022 synthetic tenant B');

INSERT INTO amendment(id,origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,status,completeness)
VALUES ('f0221000-0000-4000-8000-000000000010','state','SC',2025,'r022-smoke','SYNTHETIC-1','authorized','complete');

INSERT INTO allocation(id,amendment_id,identity_namespace,external_key,territory_role,allocated_amount,status)
VALUES ('f0221000-0000-4000-8000-000000000020','f0221000-0000-4000-8000-000000000010',
        'r022-smoke','shared-allocation','beneficiary',100.00,'allocated');
