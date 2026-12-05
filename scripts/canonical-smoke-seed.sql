INSERT INTO data_source (id,name,scope,discovery_status,official_url,proposed_method,metadata)
VALUES ('R009-SMOKE','R-009 synthetic source','state','P','https://example.invalid/r009','synthetic fixture','{"synthetic":true}');
INSERT INTO dataset (source_id,id,name,adapter_version,schema_version,auth_ref,coverage,pagination_type,cadence,manifest_keys,source_timezone,visibility,license,metadata)
VALUES ('R009-SMOKE','amendments','R-009 synthetic amendments','smoke-v1','v1','none','{"synthetic":true}','none','manual','["official_code"]','UTC','public','synthetic','{"synthetic":true}');
INSERT INTO raw_artifact (id,source_id,dataset_id,tenant_id,visibility,municipality_ibge,external_key,content_sha256,storage_key,content_type,size_bytes,metadata,version,fetched_at)
VALUES ('99999999-0000-4000-8000-999999999998','R009-SMOKE','amendments',NULL,'public','','amendment:A-77',repeat('a',64),'sha256/aa/aa/'||repeat('a',64),'text/csv',1,'{"synthetic":true}',1,now());
INSERT INTO observation (id,artifact_id,source_id,dataset_id,tenant_id,visibility,municipality_ibge,external_key,observed_at,content_sha256,schema_version,mapping_version,entity_type,metadata,coverage,fields,locator,version)
VALUES ('99999999-0000-4000-8000-999999999999','99999999-0000-4000-8000-999999999998','R009-SMOKE','amendments',NULL,'public','','amendment:A-77',now(),repeat('a',64),'v1','smoke-v1','amendment','{"synthetic":true}','{"synthetic":true}','{"official_code":"A-77"}','{"source":"synthetic"}',1);
