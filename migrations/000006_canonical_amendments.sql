BEGIN;

-- R-005 already owns these identity tables; extend them without copying or renaming identities.
ALTER TABLE public_entity
    ADD COLUMN jurisdiction text CHECK (jurisdiction IS NULL OR (jurisdiction = btrim(jurisdiction) AND jurisdiction <> '' AND length(jurisdiction) <= 128)),
    ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
CREATE INDEX idx_public_entity_jurisdiction ON public_entity(jurisdiction, external_key);

ALTER TABLE author
    ADD COLUMN jurisdiction text CHECK (jurisdiction IS NULL OR (jurisdiction = btrim(jurisdiction) AND jurisdiction <> '' AND length(jurisdiction) <= 128)),
    ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE author DROP CONSTRAINT author_identity_namespace_external_key_key;
CREATE UNIQUE INDEX uq_author_jurisdiction_identity
    ON author(jurisdiction, identity_namespace, external_key) NULLS NOT DISTINCT;
ALTER TABLE author ADD CONSTRAINT uq_author_id_jurisdiction UNIQUE (id, jurisdiction);
CREATE INDEX idx_author_jurisdiction ON author(jurisdiction, external_key);

CREATE TABLE author_mandate (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    author_id uuid NOT NULL,
    jurisdiction text NOT NULL CHECK (jurisdiction = btrim(jurisdiction) AND jurisdiction <> '' AND length(jurisdiction) <= 128),
    start_year integer NOT NULL CHECK (start_year BETWEEN 1800 AND 9999),
    end_year integer CHECK (end_year IS NULL OR end_year BETWEEN start_year AND 9999),
    party_namespace text CHECK (party_namespace IS NULL OR (party_namespace = btrim(party_namespace) AND party_namespace <> '' AND length(party_namespace) <= 128)),
    party_external_key text CHECK (party_external_key IS NULL OR (party_external_key = btrim(party_external_key) AND party_external_key <> '' AND length(party_external_key) <= 256)),
    party_label text CHECK (party_label IS NULL OR (party_label = btrim(party_label) AND party_label <> '' AND length(party_label) <= 256)),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (author_id, jurisdiction, start_year),
    UNIQUE (id, author_id),
    FOREIGN KEY (author_id, jurisdiction) REFERENCES author(id, jurisdiction) ON DELETE RESTRICT
);

CREATE TABLE amendment (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    origin_sphere text NOT NULL CHECK (origin_sphere IN ('federal','state','municipal')),
    origin_jurisdiction text NOT NULL CHECK (origin_jurisdiction = btrim(origin_jurisdiction) AND origin_jurisdiction <> '' AND length(origin_jurisdiction) <= 128),
    budget_year integer NOT NULL CHECK (budget_year BETWEEN 1800 AND 9999),
    code_namespace text NOT NULL CHECK (code_namespace = btrim(code_namespace) AND code_namespace <> '' AND length(code_namespace) <= 128),
    official_code text CHECK (official_code IS NULL OR (official_code = btrim(official_code) AND official_code <> '' AND length(official_code) <= 256)),
    provisional_key text CHECK (provisional_key IS NULL OR (provisional_key = btrim(provisional_key) AND provisional_key <> '' AND length(provisional_key) <= 256)),
    amendment_type text CHECK (amendment_type IS NULL OR (amendment_type = btrim(amendment_type) AND amendment_type <> '' AND length(amendment_type) <= 128)),
    loa text CHECK (loa IS NULL OR (loa = btrim(loa) AND loa <> '' AND length(loa) <= 256)),
    object_original text,
    status text NOT NULL CHECK (status IN ('proposed','authorized','blocked','cancelled','unknown')),
    authorized_amount numeric(20,2) CHECK (authorized_amount IS NULL OR authorized_amount >= 0),
    effective_at date,
    published_at timestamptz,
    observed_at timestamptz NOT NULL DEFAULT now(),
    completeness text NOT NULL DEFAULT 'unknown' CHECK (completeness IN ('complete','partial','unknown')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((official_code IS NULL) <> (provisional_key IS NULL))
);
CREATE UNIQUE INDEX uq_amendment_official_identity
    ON amendment(origin_sphere, origin_jurisdiction, budget_year, code_namespace, official_code)
    WHERE official_code IS NOT NULL;
CREATE UNIQUE INDEX uq_amendment_provisional_identity
    ON amendment(origin_sphere, origin_jurisdiction, budget_year, code_namespace, provisional_key)
    WHERE provisional_key IS NOT NULL;
CREATE INDEX idx_amendment_year_sphere ON amendment(origin_jurisdiction, budget_year, origin_sphere);
CREATE INDEX idx_amendment_code ON amendment(code_namespace, official_code) WHERE official_code IS NOT NULL;

CREATE TABLE amendment_author (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    amendment_id uuid NOT NULL REFERENCES amendment(id) ON DELETE RESTRICT,
    author_id uuid NOT NULL REFERENCES author(id) ON DELETE RESTRICT,
    author_mandate_id uuid,
    role text NOT NULL CHECK (role IN ('author','bench','committee','other')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (author_mandate_id, author_id) REFERENCES author_mandate(id, author_id) ON DELETE RESTRICT,
    UNIQUE (amendment_id, author_id, role)
);
CREATE INDEX idx_amendment_author_author ON amendment_author(author_id, amendment_id);

CREATE TABLE allocation (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    amendment_id uuid NOT NULL REFERENCES amendment(id) ON DELETE RESTRICT,
    identity_namespace text NOT NULL CHECK (identity_namespace = btrim(identity_namespace) AND identity_namespace <> '' AND length(identity_namespace) <= 128),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> '' AND length(external_key) <= 256),
    beneficiary_entity_id uuid REFERENCES public_entity(id) ON DELETE RESTRICT,
    municipality_ibge text REFERENCES municipality(ibge) ON DELETE RESTRICT,
    territory_role text NOT NULL CHECK (territory_role IN ('beneficiary','execution','unknown')),
    object_original text,
    allocated_amount numeric(20,2) CHECK (allocated_amount IS NULL OR allocated_amount >= 0),
    classification jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(classification) = 'object'),
    status text NOT NULL CHECK (status IN ('planned','authorized','allocated','blocked','cancelled','unknown')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (amendment_id, identity_namespace, external_key)
);
CREATE INDEX idx_allocation_amendment ON allocation(amendment_id, id);
CREATE INDEX idx_allocation_territory ON allocation(municipality_ibge, territory_role);
CREATE INDEX idx_allocation_beneficiary ON allocation(beneficiary_entity_id) WHERE beneficiary_entity_id IS NOT NULL;

CREATE TABLE instrument (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace = btrim(namespace) AND namespace <> '' AND length(namespace) <= 128),
    code text NOT NULL CHECK (code = btrim(code) AND code <> '' AND length(code) <= 256),
    kind text NOT NULL CHECK (kind = btrim(kind) AND kind <> '' AND length(kind) <= 128),
    grantor_entity_id uuid REFERENCES public_entity(id) ON DELETE RESTRICT,
    grantee_entity_id uuid REFERENCES public_entity(id) ON DELETE RESTRICT,
    proposal_code text CHECK (proposal_code IS NULL OR (proposal_code = btrim(proposal_code) AND proposal_code <> '' AND length(proposal_code) <= 256)),
    object_original text,
    valid_from date,
    valid_until date,
    total_amount numeric(20,2) CHECK (total_amount IS NULL OR total_amount >= 0),
    planned_transfer numeric(20,2) CHECK (planned_transfer IS NULL OR planned_transfer >= 0),
    documented_counterpart numeric(20,2) CHECK (documented_counterpart IS NULL OR documented_counterpart >= 0),
    status text NOT NULL CHECK (status IN ('proposed','signed','active','expired','closed','cancelled','unknown')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (namespace, code),
    CHECK (valid_until IS NULL OR valid_from IS NULL OR valid_until >= valid_from)
);
CREATE INDEX idx_instrument_status_dates ON instrument(status, valid_from, valid_until);

CREATE TABLE document (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    origin_namespace text NOT NULL CHECK (origin_namespace = btrim(origin_namespace) AND origin_namespace <> '' AND length(origin_namespace) <= 128),
    official_id text CHECK (official_id IS NULL OR (official_id = btrim(official_id) AND official_id <> '' AND length(official_id) <= 256)),
    content_sha256 text CHECK (content_sha256 IS NULL OR content_sha256 ~ '^[a-f0-9]{64}$'),
    title text NOT NULL CHECK (title = btrim(title) AND title <> '' AND length(title) <= 512),
    document_type text NOT NULL CHECK (document_type = btrim(document_type) AND document_type <> '' AND length(document_type) <= 128),
    url text CHECK (url IS NULL OR url !~* '^https?://[^/?#]*@'),
    edition text CHECK (edition IS NULL OR length(edition) <= 128),
    page text CHECK (page IS NULL OR length(page) <= 128),
    visibility text NOT NULL DEFAULT 'public' CHECK (visibility = 'public'),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((official_id IS NULL) <> (content_sha256 IS NULL))
);
CREATE UNIQUE INDEX uq_document_official_identity ON document(origin_namespace, official_id) WHERE official_id IS NOT NULL;
CREATE UNIQUE INDEX uq_document_content_identity ON document(origin_namespace, content_sha256) WHERE content_sha256 IS NOT NULL;

CREATE TABLE instrument_funding (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    instrument_id uuid NOT NULL REFERENCES instrument(id) ON DELETE RESTRICT,
    allocation_id uuid NOT NULL REFERENCES allocation(id) ON DELETE RESTRICT,
    attributed_amount numeric(20,2) CHECK (attributed_amount IS NULL OR attributed_amount >= 0),
    evidence_document_id uuid REFERENCES document(id) ON DELETE RESTRICT,
    status text NOT NULL CHECK (status IN ('proposed','confirmed','rejected','unknown')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (instrument_id, allocation_id)
);
CREATE INDEX idx_instrument_funding_allocation ON instrument_funding(allocation_id, instrument_id);

CREATE TABLE accountability (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    instrument_id uuid NOT NULL REFERENCES instrument(id) ON DELETE RESTRICT,
    cycle_key text NOT NULL CHECK (cycle_key = btrim(cycle_key) AND cycle_key <> '' AND length(cycle_key) <= 128),
    due_at date,
    submitted_at timestamptz,
    status text NOT NULL CHECK (status IN ('not_due','due','submitted','approved','rejected','unknown')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (instrument_id, cycle_key)
);
CREATE INDEX idx_accountability_instrument_status ON accountability(instrument_id, status, due_at);

CREATE TABLE document_link (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type text NOT NULL CHECK (entity_type IN ('amendment','allocation','instrument','accountability')),
    entity_id uuid NOT NULL,
    document_id uuid NOT NULL REFERENCES document(id) ON DELETE RESTRICT,
    role text NOT NULL CHECK (role = btrim(role) AND role <> '' AND length(role) <= 128),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (entity_type, entity_id, document_id, role)
);
CREATE INDEX idx_document_link_entity ON document_link(entity_type, entity_id);

CREATE TABLE canonical_revision (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type text NOT NULL CHECK (entity_type IN ('public_entity','author','author_mandate','amendment','amendment_author','allocation','instrument','instrument_funding','accountability','document','document_link')),
    entity_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    change_kind text NOT NULL CHECK (change_kind IN ('created','updated')),
    source_observation_id uuid REFERENCES observation(id) ON DELETE RESTRICT,
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (entity_type, entity_id, version)
);
CREATE INDEX idx_canonical_revision_entity ON canonical_revision(entity_type, entity_id, version DESC);

GRANT SELECT, INSERT, UPDATE ON public_entity, author, author_mandate, amendment, amendment_author,
    allocation, instrument, instrument_funding, accountability, document, document_link TO recursos_app;
GRANT SELECT, INSERT ON canonical_revision TO recursos_app;

INSERT INTO schema_migrations (version) VALUES (6);
COMMIT;
