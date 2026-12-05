INSERT INTO public_entity (id,identity_namespace,external_key,name) VALUES
 ('58000000-0000-4000-8000-000000000001','r010:smoke:entity','grantor','R-010 synthetic grantor'),
 ('58000000-0000-4000-8000-000000000002','r010:smoke:entity','recipient','R-010 synthetic recipient');
INSERT INTO amendment (id,origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,status,completeness)
VALUES ('58000000-0000-4000-8000-000000000030','state','SC',2025,'r010:smoke','R-010','authorized','complete');
INSERT INTO allocation (id,amendment_id,identity_namespace,external_key,territory_role,allocated_amount,status)
VALUES
 ('58000000-0000-4000-8000-000000000020','58000000-0000-4000-8000-000000000030','r010:smoke','main','beneficiary',200000,'allocated'),
 ('58000000-0000-4000-8000-000000000021','58000000-0000-4000-8000-000000000030','r010:smoke','concurrent-cap','beneficiary',100,'allocated'),
 ('58000000-0000-4000-8000-000000000022','58000000-0000-4000-8000-000000000030','r010:smoke','zero-balance','beneficiary',100,'allocated');
INSERT INTO instrument (id,namespace,code,kind,status)
VALUES ('58000000-0000-4000-8000-000000000010','r010:smoke','instrument-1','transfer','active');
INSERT INTO instrument_funding (id,instrument_id,allocation_id,attributed_amount,status)
VALUES
 ('58000000-0000-4000-8000-000000000040','58000000-0000-4000-8000-000000000010','58000000-0000-4000-8000-000000000020',200000,'confirmed'),
 ('58000000-0000-4000-8000-000000000041','58000000-0000-4000-8000-000000000010','58000000-0000-4000-8000-000000000021',100,'confirmed'),
 ('58000000-0000-4000-8000-000000000042','58000000-0000-4000-8000-000000000010','58000000-0000-4000-8000-000000000022',100,'confirmed');
