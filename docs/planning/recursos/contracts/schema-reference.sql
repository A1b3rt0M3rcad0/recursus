-- DDL de referência para o domínio ampliado; não execute como script ou migration de produção.
-- R-009 implementa o core canônico em migrations/000006_canonical_amendments.sql, estendendo author e public_entity de R-005.
-- R-010 implementa transferências, eventos e atribuições financeiras em migrations/000007_financial_events.sql.
-- R-007 implementa fontes, datasets, raw_artifact e observation em 000004_sources_artifacts.sql.
-- Cada dataset persiste o manifesto tipado definido em dataset-manifest.schema.json.
-- Observation preserva schema_version, mapping_version, metadata, coverage e origem do raw.
-- PostgreSQL 18+; IDs UUID gerados na aplicação ou pgcrypto. Dinheiro em BRL.
CREATE TABLE municipality (ibge text PRIMARY KEY CHECK(ibge ~ '^[0-9]{7}$'), uf text NOT NULL CHECK(uf IN ('AC','AL','AP','AM','BA','CE','DF','ES','GO','MA','MT','MS','MG','PA','PB','PR','PE','PI','RJ','RN','RS','RO','RR','SC','SP','SE','TO')), name text NOT NULL CHECK(name=btrim(name) AND name<>''));
CREATE TABLE municipality_alias (municipality_ibge text NOT NULL REFERENCES municipality ON DELETE CASCADE, alias text NOT NULL CHECK(alias=btrim(alias) AND alias<>''), PRIMARY KEY(municipality_ibge,alias));
CREATE UNIQUE INDEX uq_municipality_alias_normalized ON municipality_alias(municipality_ibge,lower(btrim(alias)));
CREATE TABLE tenant (id uuid PRIMARY KEY, name text NOT NULL CHECK(name=btrim(name) AND name<>''), municipality_ibge text REFERENCES municipality);
CREATE TABLE sync_run (id uuid PRIMARY KEY, source_id text NOT NULL, dataset_id text NOT NULL, tenant_id uuid REFERENCES tenant, run_key text NOT NULL UNIQUE, partition jsonb NOT NULL, status text NOT NULL, started_at timestamptz, finished_at timestamptz, checkpoint jsonb, counts jsonb, coverage jsonb, FOREIGN KEY (source_id,dataset_id) REFERENCES dataset(source_id,id));
CREATE TABLE public_entity (id uuid PRIMARY KEY, identity_namespace text NOT NULL CHECK(identity_namespace=btrim(identity_namespace) AND identity_namespace<>''), external_key text NOT NULL CHECK(external_key ~ '[^[:space:]]'), jurisdiction text, cnpj text CHECK(cnpj IS NULL OR cnpj ~ '^[0-9]{14}$'), name text NOT NULL CHECK(name=btrim(name) AND name<>''), municipality_ibge text REFERENCES municipality, version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(identity_namespace,external_key), UNIQUE(identity_namespace,id));
CREATE TABLE public_entity_alias (identity_namespace text NOT NULL, entity_id uuid NOT NULL, alias text NOT NULL CHECK(alias=btrim(alias) AND alias<>''), FOREIGN KEY(identity_namespace,entity_id) REFERENCES public_entity(identity_namespace,id) ON DELETE CASCADE);
CREATE UNIQUE INDEX uq_public_entity_alias_normalized ON public_entity_alias(identity_namespace,entity_id,lower(btrim(alias)));
CREATE TABLE author (id uuid PRIMARY KEY, identity_namespace text NOT NULL CHECK(identity_namespace=btrim(identity_namespace) AND identity_namespace<>''), external_key text NOT NULL CHECK(external_key ~ '[^[:space:]]'), jurisdiction text, kind text NOT NULL CHECK(kind IN ('person','party','committee','bench','other')), name text NOT NULL CHECK(name=btrim(name) AND name<>''), version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE NULLS NOT DISTINCT(jurisdiction,identity_namespace,external_key), UNIQUE(identity_namespace,id));
CREATE TABLE author_alias (identity_namespace text NOT NULL, author_id uuid NOT NULL, alias text NOT NULL CHECK(alias=btrim(alias) AND alias<>''), FOREIGN KEY(identity_namespace,author_id) REFERENCES author(identity_namespace,id) ON DELETE CASCADE);
CREATE TABLE author_mandate (id uuid PRIMARY KEY, author_id uuid NOT NULL REFERENCES author, jurisdiction text NOT NULL, start_year int NOT NULL, end_year int, party_namespace text, party_external_key text, party_label text, version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(author_id,jurisdiction,start_year), UNIQUE(id,author_id));
CREATE UNIQUE INDEX uq_author_alias_normalized ON author_alias(identity_namespace,author_id,lower(btrim(alias)));
CREATE TABLE amendment (id uuid PRIMARY KEY, origin_sphere text NOT NULL CHECK(origin_sphere IN ('federal','state','municipal')), origin_jurisdiction text NOT NULL, budget_year int NOT NULL, code_namespace text NOT NULL, official_code text, provisional_key text, amendment_type text, loa text, object_original text, status text NOT NULL, authorized_amount numeric(20,2), effective_at date, published_at timestamptz, observed_at timestamptz NOT NULL, completeness text NOT NULL, version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL, CHECK((official_code IS NULL) <> (provisional_key IS NULL)));
CREATE UNIQUE INDEX uq_amendment_official_identity ON amendment(origin_sphere,origin_jurisdiction,budget_year,code_namespace,official_code) WHERE official_code IS NOT NULL;
CREATE UNIQUE INDEX uq_amendment_provisional_identity ON amendment(origin_sphere,origin_jurisdiction,budget_year,code_namespace,provisional_key) WHERE provisional_key IS NOT NULL;
CREATE TABLE amendment_author (id uuid PRIMARY KEY, amendment_id uuid NOT NULL REFERENCES amendment, author_id uuid NOT NULL REFERENCES author, author_mandate_id uuid, role text NOT NULL, version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), FOREIGN KEY(author_mandate_id,author_id) REFERENCES author_mandate(id,author_id), UNIQUE(amendment_id,author_id,role));
-- Beneficiary identity and execution territory are separate references; the municipality's role is explicit.
CREATE TABLE allocation (id uuid PRIMARY KEY, amendment_id uuid NOT NULL REFERENCES amendment, identity_namespace text NOT NULL, external_key text NOT NULL, beneficiary_entity_id uuid REFERENCES public_entity, municipality_ibge text REFERENCES municipality, territory_role text NOT NULL CHECK(territory_role IN ('beneficiary','execution','unknown')), object_original text, allocated_amount numeric(20,2) CHECK(allocated_amount IS NULL OR allocated_amount>=0), classification jsonb NOT NULL DEFAULT '{}', status text NOT NULL, version bigint NOT NULL DEFAULT 1, UNIQUE(amendment_id,identity_namespace,external_key));
CREATE TABLE instrument (id uuid PRIMARY KEY, namespace text NOT NULL, code text NOT NULL, kind text NOT NULL, grantor_entity_id uuid REFERENCES public_entity, grantee_entity_id uuid REFERENCES public_entity, proposal_code text, object_original text, valid_from date, valid_until date, total_amount numeric(20,2), planned_transfer numeric(20,2), documented_counterpart numeric(20,2), status text NOT NULL, version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(namespace,code));
CREATE TABLE document (id uuid PRIMARY KEY, origin_namespace text NOT NULL, official_id text, content_sha256 text, title text NOT NULL, document_type text NOT NULL, url text CHECK(url IS NULL OR url !~* '^https?://[^/?#]*@'), edition text, page text, visibility text NOT NULL CHECK(visibility='public'), version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), CHECK((official_id IS NULL) <> (content_sha256 IS NULL)));
CREATE TABLE instrument_funding (id uuid PRIMARY KEY, instrument_id uuid NOT NULL REFERENCES instrument, allocation_id uuid NOT NULL REFERENCES allocation, attributed_amount numeric(20,2) CHECK(attributed_amount IS NULL OR attributed_amount>=0), evidence_document_id uuid REFERENCES document, status text NOT NULL, version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(instrument_id,allocation_id));
CREATE TABLE accountability (id uuid PRIMARY KEY, instrument_id uuid NOT NULL REFERENCES instrument, cycle_key text NOT NULL, due_at date, submitted_at timestamptz, status text NOT NULL, version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(instrument_id,cycle_key));
CREATE TABLE document_link (id uuid PRIMARY KEY, entity_type text NOT NULL, entity_id uuid NOT NULL, document_id uuid NOT NULL REFERENCES document, role text NOT NULL, version bigint NOT NULL DEFAULT 1, updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE canonical_revision (id uuid PRIMARY KEY, entity_type text NOT NULL, entity_id uuid NOT NULL, version bigint NOT NULL, change_kind text NOT NULL, source_observation_id uuid REFERENCES observation, snapshot jsonb NOT NULL, recorded_at timestamptz NOT NULL, UNIQUE(entity_type,entity_id,version));
-- recursos_app may SELECT and INSERT canonical_revision only; no UPDATE/DELETE keeps history append-only.
CREATE TABLE financial_transfer (
 id uuid PRIMARY KEY, namespace text NOT NULL, external_key text NOT NULL, instrument_id uuid REFERENCES instrument,
 sender_entity_id uuid REFERENCES public_entity, receiver_entity_id uuid REFERENCES public_entity, transfer_date date,
 source_observation_id uuid REFERENCES observation,
 amount numeric(20,2) NOT NULL CHECK(amount>0), currency text NOT NULL DEFAULT 'BRL' CHECK(currency='BRL'),
 reverses_id uuid, version bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(namespace,id), UNIQUE(namespace,external_key),
 FOREIGN KEY(namespace,reverses_id) REFERENCES financial_transfer(namespace,id) ON DELETE RESTRICT,
 CHECK(reverses_id IS NULL OR reverses_id<>id)
);
CREATE TABLE financial_event (
 id uuid PRIMARY KEY, namespace text NOT NULL, external_key text NOT NULL,
 stage text NOT NULL CHECK(stage IN ('planned','committed','liquidated','paid','received','reversed','unknown')),
 phase text NOT NULL CHECK(phase IN ('origin','local')), transfer_id uuid REFERENCES financial_transfer,
 entity_id uuid REFERENCES public_entity, instrument_id uuid REFERENCES instrument, event_date date,
 source_observation_id uuid REFERENCES observation,
 amount numeric(20,2) NOT NULL CHECK(amount>=0), currency text NOT NULL DEFAULT 'BRL' CHECK(currency='BRL'),
 reverses_id uuid, version bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(namespace,id), UNIQUE(namespace,external_key,stage,phase),
 FOREIGN KEY(namespace,reverses_id) REFERENCES financial_event(namespace,id) ON DELETE RESTRICT,
 CHECK((stage='reversed')=(reverses_id IS NOT NULL)), CHECK(stage<>'reversed' OR amount>0)
);
CREATE TABLE financial_attribution (
 event_id uuid NOT NULL REFERENCES financial_event ON DELETE RESTRICT,
 allocation_id uuid NOT NULL REFERENCES allocation ON DELETE RESTRICT,
 amount numeric(20,2) NOT NULL CHECK(amount>0), evidence_observation_id uuid REFERENCES observation,
 created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(event_id,allocation_id)
);
CREATE TABLE financial_coverage (
 id uuid PRIMARY KEY, namespace text NOT NULL, external_key text NOT NULL, instrument_id uuid NOT NULL REFERENCES instrument,
 allocation_id uuid NOT NULL REFERENCES allocation, phase text NOT NULL CHECK(phase IN ('origin','local')),
 stage text NOT NULL CHECK(stage IN ('planned','committed','liquidated','paid','received','unknown')),
 period_start date NOT NULL, period_end date NOT NULL,
 completeness text NOT NULL CHECK(completeness IN ('complete','partial','unknown')), observed_at timestamptz NOT NULL,
 source_observation_id uuid REFERENCES observation,
 UNIQUE(namespace,external_key), CHECK(period_end>=period_start)
);
-- R-012 replaces the early assertion sketch with append-only, source-keyed assertions,
-- versioned precedence policies and selections, identity groups, aliases and conflict views.
-- See migrations/000009_identity_resolution.sql for the authoritative production DDL.
CREATE TABLE reconciliation (id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES tenant, state text NOT NULL, proposal jsonb NOT NULL, version bigint NOT NULL DEFAULT 1, created_by text NOT NULL, approved_by text, approved_version bigint, created_at timestamptz NOT NULL);
CREATE TABLE evidence (id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES tenant, reconciliation_id uuid REFERENCES reconciliation, observation_id uuid REFERENCES observation, external_locator jsonb, rationale text NOT NULL, created_at timestamptz NOT NULL);
CREATE TABLE external_reference (id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES tenant, system text NOT NULL, entity_type text NOT NULL, external_id text NOT NULL, snapshot_hash text, UNIQUE(tenant_id,system,entity_type,external_id), UNIQUE(tenant_id,id));
CREATE TABLE funding_project_link (id uuid PRIMARY KEY, tenant_id uuid NOT NULL REFERENCES tenant, allocation_id uuid NOT NULL REFERENCES allocation, external_reference_id uuid NOT NULL, reconciliation_id uuid NOT NULL REFERENCES reconciliation, amount numeric(20,2) CHECK(amount>=0), state text NOT NULL, version bigint NOT NULL DEFAULT 1, FOREIGN KEY(tenant_id,external_reference_id) REFERENCES external_reference(tenant_id,id));
CREATE TABLE audit_event (id uuid PRIMARY KEY, tenant_id uuid REFERENCES tenant, actor text NOT NULL, action text NOT NULL, entity_id uuid, request_id text NOT NULL, before_data jsonb, after_data jsonb, created_at timestamptz NOT NULL);
CREATE INDEX ix_alloc_territory ON allocation(municipality_ibge,territory_role);
CREATE INDEX ix_amend_year ON amendment(origin_jurisdiction,budget_year,origin_sphere);
CREATE INDEX ix_event_date ON financial_event(phase,stage,event_date);
CREATE INDEX ix_assertion_entity ON assertion(entity_type,entity_id,field);
-- R-009 implementa author_mandate, documentos, prestação de contas, funding N:N e histórico append-only em 000006.
-- R-010 implementa rows financeiras append-only, reversões positivas referenciadas e atribuições verificadas em 000007.
-- Triggers usam advisory locks transacionais para validar tetos por evento e por alocação/fase/estágio.
-- Saldo reporta recebido local menos pago local na mesma alocação/período; transfers, origem e outros estágios não entram.
-- Saldo é null se uma das coberturas recebida/paga estiver ausente ou não completa, ou houver evento local não atribuído.
-- Completo sem linhas é 0.00; saldo negativo permanece sinalizado. Valores de transporte são strings decimais BRL.
-- Este DDL continua sendo referência; schema de produção é definido pelas migrations numeradas.

-- R-012: canonical identity-resolution surface (authoritative DDL is migration 9).
CREATE TABLE identity_group (
 id uuid PRIMARY KEY, entity_type text NOT NULL,
 representative_entity_id uuid NOT NULL, version bigint NOT NULL DEFAULT 1,
 status text NOT NULL DEFAULT 'active', merged_into_group_id uuid REFERENCES identity_group(id)
);
CREATE TABLE identity_group_member (
 identity_group_id uuid NOT NULL REFERENCES identity_group(id), entity_type text NOT NULL,
 entity_id uuid NOT NULL, is_representative boolean NOT NULL DEFAULT false,
 PRIMARY KEY(entity_type,entity_id)
);
CREATE TABLE identity_alias (
 id uuid PRIMARY KEY, entity_type text NOT NULL, entity_id uuid NOT NULL,
 identity_namespace text NOT NULL, external_key text NOT NULL,
 jurisdiction text, budget_year integer,
 evidence_observation_id uuid NOT NULL REFERENCES observation,
 rationale text NOT NULL, created_by text NOT NULL
);
CREATE TABLE identity_candidate (
 id uuid PRIMARY KEY, entity_type text NOT NULL,
 left_entity_id uuid NOT NULL, right_entity_id uuid NOT NULL,
 reason_code text NOT NULL, signals jsonb NOT NULL, created_by text NOT NULL
);
CREATE TABLE identity_candidate_decision (
 candidate_id uuid NOT NULL REFERENCES identity_candidate,
 version bigint NOT NULL, decision text NOT NULL,
 rationale text NOT NULL, decided_by text NOT NULL, request_id text NOT NULL UNIQUE,
 PRIMARY KEY(candidate_id,version)
);
CREATE TABLE assertion (
 id uuid PRIMARY KEY, entity_type text NOT NULL, entity_id uuid NOT NULL, field text NOT NULL,
 source_id text NOT NULL, source_record_key text NOT NULL, observation_id uuid NOT NULL REFERENCES observation,
 supersedes_id uuid REFERENCES assertion, value jsonb NOT NULL, observed_at timestamptz NOT NULL
);
CREATE TABLE identity_precedence_policy (
 entity_type text NOT NULL, field text NOT NULL, policy_version bigint NOT NULL,
 source_id text NOT NULL, priority integer NOT NULL, effective_from timestamptz NOT NULL,
 effective_until timestamptz, rationale text NOT NULL, created_by text NOT NULL,
 PRIMARY KEY(entity_type,field,policy_version,source_id,effective_from)
);
CREATE TABLE assertion_selection (
 id uuid PRIMARY KEY, request_id text NOT NULL UNIQUE, entity_type text NOT NULL, entity_id uuid NOT NULL,
 field text NOT NULL, version bigint NOT NULL, assertion_id uuid NOT NULL REFERENCES assertion,
 policy_version bigint NOT NULL, as_of timestamptz NOT NULL, manual_override boolean NOT NULL,
 rationale text NOT NULL, conflicts jsonb NOT NULL DEFAULT '[]'::jsonb, selected_by text NOT NULL
);
CREATE TABLE identity_resolution_event (
 id uuid PRIMARY KEY, request_id text NOT NULL, action text NOT NULL, entity_type text NOT NULL,
 entity_id uuid, source_group_id uuid REFERENCES identity_group, target_group_id uuid REFERENCES identity_group,
 evidence_observation_id uuid NOT NULL REFERENCES observation, rationale text NOT NULL, actor text NOT NULL,
 details jsonb NOT NULL
);
CREATE TABLE identity_assertion_conflict (
 id uuid PRIMARY KEY, identity_group_id uuid NOT NULL REFERENCES identity_group,
 field text NOT NULL, left_assertion_id uuid NOT NULL REFERENCES assertion,
 right_assertion_id uuid NOT NULL REFERENCES assertion, detected_at timestamptz NOT NULL
);
-- Current conflict and selection views collapse mirrored members to the active identity group.
