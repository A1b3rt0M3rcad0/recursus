BEGIN;

DO $migration$
BEGIN
    CREATE ROLE recursos_reconciliation_guard NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
EXCEPTION
    WHEN duplicate_object THEN NULL;
END
$migration$;
ALTER ROLE recursos_reconciliation_guard NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;

CREATE TABLE external_reference (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    system text NOT NULL CHECK (system = btrim(system) AND system ~ '^[a-z][a-z0-9._:-]{0,63}$'),
    entity_type text NOT NULL CHECK (entity_type = 'project'),
    external_id text NOT NULL CHECK (external_id = btrim(external_id) AND external_id <> '' AND length(external_id) <= 512),
    snapshot_hash text CHECK (snapshot_hash IS NULL OR snapshot_hash ~ '^[a-f0-9]{64}$'),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_by text NOT NULL CHECK (created_by = btrim(created_by) AND created_by <> '' AND length(created_by) <= 255),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, system, entity_type, external_id)
);

CREATE TABLE reconciliation (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    allocation_id uuid NOT NULL REFERENCES allocation(id) ON DELETE RESTRICT,
    external_reference_id uuid NOT NULL,
    state text NOT NULL CHECK (state IN ('candidate','investigating','proposed','approved','rejected','applied','verified','failed','stale')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    evidence_version bigint NOT NULL DEFAULT 0 CHECK (evidence_version >= 0),
    current_proposal_version bigint,
    approved_by text CHECK (approved_by IS NULL OR (approved_by = btrim(approved_by) AND approved_by <> '' AND length(approved_by) <= 255)),
    approved_version bigint,
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 4000),
    created_by text NOT NULL CHECK (created_by = btrim(created_by) AND created_by <> '' AND length(created_by) <= 255),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, external_reference_id) REFERENCES external_reference(tenant_id, id) ON DELETE RESTRICT,
    CHECK ((approved_by IS NULL AND approved_version IS NULL) OR
           (approved_by IS NOT NULL AND approved_version IS NOT NULL AND approved_version > 0))
);
CREATE INDEX idx_reconciliation_tenant_updated ON reconciliation(tenant_id, updated_at DESC, id);
CREATE INDEX idx_reconciliation_allocation ON reconciliation(allocation_id, state);

CREATE TABLE reconciliation_evidence (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    reconciliation_id uuid NOT NULL,
    observation_id uuid REFERENCES observation(id) ON DELETE RESTRICT,
    external_locator jsonb CHECK (external_locator IS NULL OR jsonb_typeof(external_locator) = 'object'),
    snapshot_hash text NOT NULL CHECK (snapshot_hash ~ '^[a-f0-9]{64}$'),
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 4000),
    created_by text NOT NULL CHECK (created_by = btrim(created_by) AND created_by <> '' AND length(created_by) <= 255),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, reconciliation_id) REFERENCES reconciliation(tenant_id, id) ON DELETE RESTRICT,
    CHECK (observation_id IS NOT NULL OR external_locator IS NOT NULL)
);
CREATE INDEX idx_reconciliation_evidence_record ON reconciliation_evidence(tenant_id, reconciliation_id, created_at, id);

CREATE TABLE reconciliation_proposal (
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    reconciliation_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    evidence_version bigint NOT NULL CHECK (evidence_version > 0),
    snapshot_hash text NOT NULL CHECK (snapshot_hash ~ '^[a-f0-9]{64}$'),
    amount numeric(20,2) CHECK (amount IS NULL OR amount >= 0),
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 4000),
    evidence_ids uuid[] NOT NULL CHECK (cardinality(evidence_ids) > 0 AND cardinality(evidence_ids) <= 100),
    divergences jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(divergences) = 'array'),
    proposed_by text NOT NULL CHECK (proposed_by = btrim(proposed_by) AND proposed_by <> '' AND length(proposed_by) <= 255),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, reconciliation_id, version),
    FOREIGN KEY (tenant_id, reconciliation_id) REFERENCES reconciliation(tenant_id, id) ON DELETE RESTRICT
);

CREATE TABLE reconciliation_decision (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    reconciliation_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    decision text NOT NULL CHECK (decision IN ('approve','reject')),
    snapshot_hash text NOT NULL CHECK (snapshot_hash ~ '^[a-f0-9]{64}$'),
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 4000),
    actor text NOT NULL CHECK (actor = btrim(actor) AND actor <> '' AND length(actor) <= 255),
    actor_type text NOT NULL CHECK (actor_type = 'user'),
    idempotency_key text NOT NULL CHECK (idempotency_key ~ '^[A-Za-z0-9._:-]{16,128}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, reconciliation_id) REFERENCES reconciliation(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (tenant_id, reconciliation_id, version)
);

CREATE TABLE reconciliation_divergence (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    reconciliation_id uuid NOT NULL,
    proposal_version bigint NOT NULL,
    field text NOT NULL CHECK (field ~ '^[a-z][a-z0-9_.:-]{0,63}$'),
    internal_value text NOT NULL CHECK (internal_value = btrim(internal_value) AND internal_value <> '' AND length(internal_value) <= 512),
    external_value text NOT NULL CHECK (external_value = btrim(external_value) AND external_value <> '' AND length(external_value) <= 512),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, reconciliation_id, proposal_version)
        REFERENCES reconciliation_proposal(tenant_id, reconciliation_id, version) ON DELETE RESTRICT
);
CREATE INDEX idx_reconciliation_divergence_record ON reconciliation_divergence(tenant_id, reconciliation_id, proposal_version);

CREATE TABLE funding_project_link (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    allocation_id uuid NOT NULL REFERENCES allocation(id) ON DELETE RESTRICT,
    external_reference_id uuid NOT NULL,
    reconciliation_id uuid NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    state text NOT NULL CHECK (state IN ('pending_external','external_applied_pending_record','failed','verified','revoked')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    expected_snapshot_hash text NOT NULL CHECK (expected_snapshot_hash ~ '^[a-f0-9]{64}$'),
    readback_snapshot_hash text CHECK (readback_snapshot_hash IS NULL OR readback_snapshot_hash ~ '^[a-f0-9]{64}$'),
    readback_amount numeric(20,2) CHECK (readback_amount IS NULL OR readback_amount >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, reconciliation_id),
    FOREIGN KEY (tenant_id, external_reference_id) REFERENCES external_reference(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, reconciliation_id) REFERENCES reconciliation(tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX idx_funding_project_link_allocation ON funding_project_link(allocation_id, state);
CREATE UNIQUE INDEX uq_funding_project_link_pending_external_reference
    ON funding_project_link(tenant_id, external_reference_id)
    WHERE state IN ('pending_external','external_applied_pending_record');

CREATE TABLE external_link_event (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    external_link_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    outcome text NOT NULL CHECK (outcome IN ('pending_external','applied','readback_mismatch','verified','failed','reversed','revoked')),
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 4000),
    actor text NOT NULL CHECK (actor = btrim(actor) AND actor <> '' AND length(actor) <= 255),
    snapshot_hash text CHECK (snapshot_hash IS NULL OR snapshot_hash ~ '^[a-f0-9]{64}$'),
    readback_amount numeric(20,2) CHECK (readback_amount IS NULL OR readback_amount >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, external_link_id) REFERENCES funding_project_link(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (tenant_id, external_link_id, version)
);

CREATE TABLE reconciliation_event (
    id bigserial PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    reconciliation_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    event_type text NOT NULL CHECK (event_type ~ '^[a-z][a-z0-9_.:-]{0,63}$'),
    actor text NOT NULL CHECK (actor = btrim(actor) AND actor <> '' AND length(actor) <= 255),
    details jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, reconciliation_id) REFERENCES reconciliation(tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX idx_reconciliation_event_history ON reconciliation_event(tenant_id, reconciliation_id, created_at, id);

CREATE TABLE reconciliation_idempotency (
    tenant_id uuid NOT NULL REFERENCES tenant(id) ON DELETE RESTRICT,
    idempotency_key text NOT NULL CHECK (idempotency_key ~ '^[A-Za-z0-9._:-]{16,128}$'),
    command text NOT NULL CHECK (command ~ '^[a-z][a-z0-9_.:-]{0,63}$'),
    request_hash text NOT NULL CHECK (request_hash ~ '^[a-f0-9]{64}$'),
    result jsonb NOT NULL CHECK (jsonb_typeof(result) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, idempotency_key)
);

CREATE TABLE allocation_link_totals (
    allocation_id uuid PRIMARY KEY REFERENCES allocation(id) ON DELETE RESTRICT,
    active_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (active_amount >= 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

DO $migration$
DECLARE table_name text;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'external_reference','reconciliation','reconciliation_evidence','reconciliation_proposal',
        'reconciliation_decision','reconciliation_divergence','funding_project_link',
        'external_link_event','reconciliation_event','reconciliation_idempotency'
    ] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', table_name);
        EXECUTE format(
            'CREATE POLICY tenant_scope ON %I FOR ALL TO recursos_app USING (
                current_setting(''app.platform_admin'', true) = ''true'' OR
                tenant_id::text = ANY(string_to_array(COALESCE(current_setting(''app.tenant_ids'', true), ''''), '',''))
             ) WITH CHECK (
                current_setting(''app.platform_admin'', true) = ''true'' OR
                tenant_id::text = ANY(string_to_array(COALESCE(current_setting(''app.tenant_ids'', true), ''''), '',''))
             )', table_name
        );
    END LOOP;
END
$migration$;

GRANT SELECT, INSERT ON external_reference, reconciliation, reconciliation_evidence,
    reconciliation_proposal, reconciliation_decision, reconciliation_divergence,
    funding_project_link, external_link_event, reconciliation_event, reconciliation_idempotency
TO recursos_app;
GRANT UPDATE (snapshot_hash, version, updated_at) ON external_reference TO recursos_app;
GRANT UPDATE (state, version, evidence_version, current_proposal_version, approved_by, approved_version, updated_at)
    ON reconciliation TO recursos_app;
GRANT UPDATE (state, version, readback_snapshot_hash, readback_amount, updated_at)
    ON funding_project_link TO recursos_app;
GRANT USAGE, SELECT ON SEQUENCE reconciliation_event_id_seq TO recursos_app;

CREATE FUNCTION guard_reconciliation_history() RETURNS trigger
LANGUAGE plpgsql AS $function$
BEGIN
    RAISE EXCEPTION 'reconciliation history is append-only'
        USING ERRCODE = '55000';
END;
$function$;
REVOKE ALL ON FUNCTION guard_reconciliation_history() FROM PUBLIC;
CREATE TRIGGER reconciliation_evidence_immutable
    BEFORE UPDATE OR DELETE ON reconciliation_evidence
    FOR EACH ROW EXECUTE FUNCTION guard_reconciliation_history();
CREATE TRIGGER reconciliation_proposal_immutable
    BEFORE UPDATE OR DELETE ON reconciliation_proposal
    FOR EACH ROW EXECUTE FUNCTION guard_reconciliation_history();
CREATE TRIGGER reconciliation_decision_immutable
    BEFORE UPDATE OR DELETE ON reconciliation_decision
    FOR EACH ROW EXECUTE FUNCTION guard_reconciliation_history();
CREATE TRIGGER reconciliation_divergence_immutable
    BEFORE UPDATE OR DELETE ON reconciliation_divergence
    FOR EACH ROW EXECUTE FUNCTION guard_reconciliation_history();
CREATE TRIGGER external_link_event_immutable
    BEFORE UPDATE OR DELETE ON external_link_event
    FOR EACH ROW EXECUTE FUNCTION guard_reconciliation_history();
CREATE TRIGGER reconciliation_event_immutable
    BEFORE UPDATE OR DELETE ON reconciliation_event
    FOR EACH ROW EXECUTE FUNCTION guard_reconciliation_history();

GRANT SELECT ON allocation TO recursos_reconciliation_guard;
GRANT UPDATE (allocated_amount) ON allocation TO recursos_reconciliation_guard;
GRANT SELECT ON external_reference, funding_project_link TO recursos_reconciliation_guard;
GRANT USAGE ON SCHEMA public TO recursos_reconciliation_guard;
GRANT SELECT, INSERT, UPDATE ON allocation_link_totals TO recursos_reconciliation_guard;
CREATE POLICY external_reference_reconciliation_guard_read ON external_reference
    FOR SELECT TO recursos_reconciliation_guard USING (
        current_setting('app.platform_admin', true) = 'true' OR
        tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
    );
CREATE POLICY funding_project_link_reconciliation_guard_read ON funding_project_link
    FOR SELECT TO recursos_reconciliation_guard USING (
        current_setting('app.platform_admin', true) = 'true' OR
        tenant_id::text = ANY(string_to_array(COALESCE(current_setting('app.tenant_ids', true), ''), ','))
    );
CREATE FUNCTION enforce_funding_project_link_ceiling() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, public
AS $function$
DECLARE
    ceiling_amount numeric(20,2);
    reserved_amount numeric(20,2);
    current_snapshot_hash text;
    old_active numeric(20,2) := 0;
    new_active numeric(20,2) := 0;
BEGIN
    IF TG_OP = 'UPDATE' AND (
        OLD.tenant_id IS DISTINCT FROM NEW.tenant_id OR
        OLD.allocation_id IS DISTINCT FROM NEW.allocation_id OR
        OLD.external_reference_id IS DISTINCT FROM NEW.external_reference_id OR
        OLD.reconciliation_id IS DISTINCT FROM NEW.reconciliation_id OR
        OLD.amount IS DISTINCT FROM NEW.amount OR
        OLD.expected_snapshot_hash IS DISTINCT FROM NEW.expected_snapshot_hash
    ) THEN
        RAISE EXCEPTION 'external link identity and amount are immutable'
            USING ERRCODE = '55000';
    END IF;

    IF TG_OP = 'UPDATE' AND NEW.state = 'revoked' AND
       OLD.state IN ('external_applied_pending_record','verified') AND
       (NEW.readback_amount IS DISTINCT FROM 0::numeric OR NEW.readback_snapshot_hash IS NULL) THEN
        RAISE EXCEPTION 'external side effect must be read back as reversed before releasing its reservation'
            USING ERRCODE = '23514', CONSTRAINT = 'funding_project_link_external_rollback_unconfirmed';
    END IF;

    IF TG_OP = 'UPDATE' AND NEW.state = 'revoked' AND
       OLD.state IN ('external_applied_pending_record','verified') THEN
        SELECT snapshot_hash INTO current_snapshot_hash
          FROM public.external_reference
         WHERE tenant_id = NEW.tenant_id AND id = NEW.external_reference_id;
        IF current_snapshot_hash IS NULL OR NEW.readback_snapshot_hash IS NOT DISTINCT FROM current_snapshot_hash THEN
            RAISE EXCEPTION 'external reversal must use a fresh snapshot hash'
                USING ERRCODE = '23514', CONSTRAINT = 'funding_project_link_reversal_snapshot_not_fresh';
        END IF;
        IF EXISTS (
            SELECT 1 FROM public.funding_project_link
             WHERE tenant_id = NEW.tenant_id AND external_reference_id = NEW.external_reference_id
               AND id <> NEW.id AND state IN ('pending_external','external_applied_pending_record')
        ) THEN
            RAISE EXCEPTION 'external reversal conflicts with another pending link'
                USING ERRCODE = '23514', CONSTRAINT = 'funding_project_link_reversal_pending_sibling';
        END IF;
    END IF;

    SELECT allocated_amount INTO ceiling_amount
      FROM public.allocation
     WHERE id = NEW.allocation_id
     FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'allocation not found' USING ERRCODE = '23503';
    END IF;
    IF ceiling_amount IS NULL THEN
        RAISE EXCEPTION 'allocation ceiling is unknown'
            USING ERRCODE = '23514', CONSTRAINT = 'funding_project_link_ceiling_unknown';
    END IF;

    INSERT INTO public.allocation_link_totals(allocation_id, active_amount)
    VALUES (NEW.allocation_id, 0)
    ON CONFLICT (allocation_id) DO NOTHING;
    SELECT COALESCE(active_amount,0) INTO reserved_amount
      FROM public.allocation_link_totals
     WHERE allocation_id = NEW.allocation_id
     FOR UPDATE;

    IF TG_OP = 'UPDATE' AND OLD.state IN ('pending_external','external_applied_pending_record','verified') THEN
        old_active := OLD.amount;
    END IF;
    IF NEW.state IN ('pending_external','external_applied_pending_record','verified') THEN
        new_active := NEW.amount;
    END IF;
    reserved_amount := reserved_amount - old_active + new_active;
    IF reserved_amount < 0 OR reserved_amount > ceiling_amount THEN
        RAISE EXCEPTION 'external links exceed allocation ceiling'
            USING ERRCODE = '23514', CONSTRAINT = 'funding_project_link_ceiling';
    END IF;
    UPDATE public.allocation_link_totals
       SET active_amount = reserved_amount, updated_at = now()
     WHERE allocation_id = NEW.allocation_id;
    RETURN NEW;
END;
$function$;
ALTER FUNCTION enforce_funding_project_link_ceiling() OWNER TO recursos_reconciliation_guard;
REVOKE ALL ON FUNCTION enforce_funding_project_link_ceiling() FROM PUBLIC;

CREATE FUNCTION validate_funding_project_link_transition() RETURNS trigger
LANGUAGE plpgsql AS $function$
BEGIN
    IF TG_OP = 'UPDATE' AND NOT (
        (OLD.state = 'pending_external' AND NEW.state IN ('pending_external','external_applied_pending_record','verified','failed')) OR
        (OLD.state = 'external_applied_pending_record' AND NEW.state IN ('external_applied_pending_record','verified','revoked')) OR
        (OLD.state = 'verified' AND NEW.state = 'revoked') OR
        (OLD.state = 'failed' AND NEW.state = 'revoked')
    ) THEN
        RAISE EXCEPTION 'invalid external link state transition'
            USING ERRCODE = '23514', CONSTRAINT = 'funding_project_link_state_transition';
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.version <> OLD.version + 1 THEN
        RAISE EXCEPTION 'external link version must increase by one'
            USING ERRCODE = '23514', CONSTRAINT = 'funding_project_link_version';
    END IF;
    RETURN NEW;
END;
$function$;
REVOKE ALL ON FUNCTION validate_funding_project_link_transition() FROM PUBLIC;
CREATE TRIGGER funding_project_link_transition_guard
    BEFORE UPDATE ON funding_project_link
    FOR EACH ROW EXECUTE FUNCTION validate_funding_project_link_transition();
CREATE TRIGGER funding_project_link_ceiling_guard
    BEFORE INSERT OR UPDATE ON funding_project_link
    FOR EACH ROW EXECUTE FUNCTION enforce_funding_project_link_ceiling();

CREATE FUNCTION enforce_reserved_allocation_ceiling() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, public
AS $function$
DECLARE
    reserved_amount numeric(20,2) := 0;
BEGIN
    SELECT COALESCE(active_amount,0) INTO reserved_amount
      FROM public.allocation_link_totals
     WHERE allocation_id = NEW.id
     FOR UPDATE;
    IF reserved_amount > 0 AND (NEW.allocated_amount IS NULL OR reserved_amount > NEW.allocated_amount) THEN
        RAISE EXCEPTION 'allocation amount is below active external link reservations'
            USING ERRCODE = '23514', CONSTRAINT = 'allocation_link_ceiling';
    END IF;
    RETURN NEW;
END;
$function$;
ALTER FUNCTION enforce_reserved_allocation_ceiling() OWNER TO recursos_reconciliation_guard;
REVOKE ALL ON FUNCTION enforce_reserved_allocation_ceiling() FROM PUBLIC;
CREATE TRIGGER allocation_link_ceiling_guard
    BEFORE UPDATE OF allocated_amount ON allocation
    FOR EACH ROW EXECUTE FUNCTION enforce_reserved_allocation_ceiling();

INSERT INTO schema_migrations(version) VALUES (11);

COMMIT;
