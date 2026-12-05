INSERT INTO data_source (id,name,scope,discovery_status,official_url,proposed_method,metadata)
VALUES
    ('R012-SMOKE-CGU','R-012 synthetic CGU source','federal','P','https://example.invalid/r012/cgu','synthetic fixture','{"synthetic":true}'),
    ('R012-SMOKE-TCE','R-012 synthetic TCE source','state','P','https://example.invalid/r012/tce','synthetic fixture','{"synthetic":true}');
INSERT INTO dataset (source_id,id,name,adapter_version,schema_version,auth_ref,coverage,pagination_type,cadence,manifest_keys,source_timezone,visibility,license,metadata)
VALUES
    ('R012-SMOKE-CGU','amendments','R-012 synthetic amendments','smoke-v1','r012-v1','none','{"synthetic":true}','none','manual','["official_code"]','UTC','public','synthetic','{"synthetic":true}'),
    ('R012-SMOKE-TCE','amendments','R-012 synthetic amendments','smoke-v1','r012-v1','none','{"synthetic":true}','none','manual','["official_code"]','UTC','public','synthetic','{"synthetic":true}');

INSERT INTO raw_artifact (id,source_id,dataset_id,visibility,municipality_ibge,external_key,content_sha256,storage_key,content_type,size_bytes,metadata,version,fetched_at)
VALUES
    ('91000000-0000-4000-8000-000000000101','R012-SMOKE-CGU','amendments','public','','cgu-record',repeat('a',64),'sha256/aa/aa/'||repeat('a',64),'application/json',1,'{"synthetic":true}',1,'2025-01-02T00:00:00Z'),
    ('91000000-0000-4000-8000-000000000102','R012-SMOKE-TCE','amendments','public','','tce-record',repeat('b',64),'sha256/bb/bb/'||repeat('b',64),'application/json',1,'{"synthetic":true}',1,'2025-01-03T00:00:00Z'),
    ('91000000-0000-4000-8000-000000000103','R012-SMOKE-TCE','amendments','public','','tce-record',repeat('c',64),'sha256/cc/cc/'||repeat('c',64),'application/json',1,'{"synthetic":true}',2,'2025-01-04T00:00:00Z'),
    ('91000000-0000-4000-8000-000000000104','R012-SMOKE-TCE','amendments','public','','tce-record-2',repeat('d',64),'sha256/dd/dd/'||repeat('d',64),'application/json',1,'{"synthetic":true}',1,'2025-01-05T00:00:00Z'),
    ('91000000-0000-4000-8000-000000000105','R012-SMOKE-CGU','amendments','public','','cgu-record',repeat('e',64),'sha256/ee/ee/'||repeat('e',64),'application/json',1,'{"synthetic":true}',2,'2025-01-04T12:00:00Z'),
    ('91000000-0000-4000-8000-000000000106','R012-SMOKE-CGU','amendments','public','','third-record',repeat('f',64),'sha256/ff/ff/'||repeat('f',64),'application/json',1,'{"synthetic":true}',1,'2025-01-06T00:00:00Z');
INSERT INTO observation (id,artifact_id,source_id,dataset_id,visibility,municipality_ibge,external_key,observed_at,content_sha256,schema_version,mapping_version,entity_type,metadata,coverage,fields,locator,version)
VALUES
    ('92000000-0000-4000-8000-000000000101','91000000-0000-4000-8000-000000000101','R012-SMOKE-CGU','amendments','public','','cgu-record','2025-01-02T00:00:00Z',repeat('a',64),'r012-v1','r012-v1','amendment','{"synthetic":true}','{"synthetic":true}','{"identity_namespace":"R012-SMOKE-CGU","identity_external_key":"00042","official_code":"00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":100}','{"source":"synthetic"}',1),
    ('92000000-0000-4000-8000-000000000102','91000000-0000-4000-8000-000000000102','R012-SMOKE-TCE','amendments','public','','tce-record','2025-01-03T00:00:00Z',repeat('b',64),'r012-v1','r012-v1','amendment','{"synthetic":true}','{"synthetic":true}','{"identity_namespace":"R012-SMOKE-TCE","identity_external_key":"00042","official_code":"00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":100}','{"source":"synthetic"}',1),
    ('92000000-0000-4000-8000-000000000103','91000000-0000-4000-8000-000000000103','R012-SMOKE-TCE','amendments','public','','tce-record','2025-01-04T00:00:00Z',repeat('c',64),'r012-v1','r012-v1','amendment','{"synthetic":true}','{"synthetic":true}','{"identity_namespace":"R012-SMOKE-TCE","identity_external_key":"00042","official_code":"00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":120}','{"source":"synthetic"}',2),
    ('92000000-0000-4000-8000-000000000104','91000000-0000-4000-8000-000000000104','R012-SMOKE-TCE','amendments','public','','tce-record-2','2025-01-05T00:00:00Z',repeat('d',64),'r012-v1','r012-v1','amendment','{"synthetic":true}','{"synthetic":true}','{"identity_namespace":"R012-SMOKE-TCE","identity_external_key":"00042","official_code":"00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":130}','{"source":"synthetic"}',1),
    ('92000000-0000-4000-8000-000000000105','91000000-0000-4000-8000-000000000105','R012-SMOKE-CGU','amendments','public','','cgu-record','2025-01-04T12:00:00Z',repeat('e',64),'r012-v1','r012-v1','amendment','{"synthetic":true}','{"synthetic":true}','{"identity_namespace":"R012-SMOKE-CGU","identity_external_key":"00042","official_code":"00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":110}','{"source":"synthetic"}',2),
    ('92000000-0000-4000-8000-000000000106','91000000-0000-4000-8000-000000000106','R012-SMOKE-CGU','amendments','public','','third-record','2025-01-06T00:00:00Z',repeat('f',64),'r012-v1','r012-v1','amendment','{"synthetic":true}','{"synthetic":true}','{"identity_namespace":"R012-SMOKE-THIRD","identity_external_key":"00042","official_code":"00042","jurisdiction":"SC","budget_year":2025,"authorized_amount":100}','{"source":"synthetic"}',1);

INSERT INTO amendment (id,origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code,provisional_key,object_original,status,authorized_amount,completeness)
VALUES
    ('93000000-0000-4000-8000-000000000101','federal','SC',2025,'R012-SMOKE-CGU','00042',NULL,'Construção de UBS no bairro Centro','authorized',100,'complete'),
    ('93000000-0000-4000-8000-000000000102','federal','SC',2025,'R012-SMOKE-TCE','00042',NULL,'Construcao de UBS no bairro Centro','authorized',100,'complete'),
    ('93000000-0000-4000-8000-000000000103','federal','RS',2025,'R012-SMOKE-CGU','00042',NULL,'Construção de UBS no bairro Centro','authorized',100,'complete'),
    ('93000000-0000-4000-8000-000000000104','federal','SC',2025,'R012-SMOKE-LOCAL',NULL,'provisional-a','Construção de UBS no bairro Centro','proposed',100,'partial'),
    ('93000000-0000-4000-8000-000000000105','federal','SC',2025,'R012-SMOKE-LOCAL',NULL,'provisional-b','Construção de UBS no bairro Centro','proposed',100,'partial'),
    ('93000000-0000-4000-8000-000000000106','federal','SC',2025,'R012-SMOKE-THIRD','00042',NULL,'Construção de UBS no bairro Centro','authorized',100,'complete');
