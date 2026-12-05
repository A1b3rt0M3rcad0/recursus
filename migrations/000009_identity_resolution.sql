BEGIN;

CREATE TABLE identity_group (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type text NOT NULL CHECK (entity_type IN ('public_entity','author','amendment','allocation','instrument','financial_event')),
    representative_entity_id uuid NOT NULL,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','merged')),
    merged_into_group_id uuid REFERENCES identity_group(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'active' AND merged_into_group_id IS NULL) OR (status = 'merged' AND merged_into_group_id IS NOT NULL)),
    UNIQUE (id, entity_type)
);

CREATE TABLE identity_group_member (
    identity_group_id uuid NOT NULL,
    entity_type text NOT NULL,
    entity_id uuid NOT NULL,
    is_representative boolean NOT NULL DEFAULT false,
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (entity_type, entity_id),
    UNIQUE (identity_group_id, entity_type, entity_id),
    FOREIGN KEY (identity_group_id, entity_type) REFERENCES identity_group(id, entity_type) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX uq_identity_group_representative
    ON identity_group_member(identity_group_id) WHERE is_representative;
CREATE INDEX idx_identity_group_member_group ON identity_group_member(identity_group_id, entity_type, entity_id);

WITH canonical_records(entity_type, entity_id) AS MATERIALIZED (
    SELECT 'public_entity', id FROM public_entity
    UNION ALL SELECT 'author', id FROM author
    UNION ALL SELECT 'amendment', id FROM amendment
    UNION ALL SELECT 'allocation', id FROM allocation
    UNION ALL SELECT 'instrument', id FROM instrument
    UNION ALL SELECT 'financial_event', id FROM financial_event
), inserted_groups AS (
    INSERT INTO identity_group (entity_type, representative_entity_id)
    SELECT entity_type, entity_id FROM canonical_records
    RETURNING id, entity_type, representative_entity_id
)
INSERT INTO identity_group_member (identity_group_id, entity_type, entity_id, is_representative)
SELECT id, entity_type, representative_entity_id, true FROM inserted_groups;

CREATE FUNCTION register_identity_group() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    group_id uuid;
BEGIN
    INSERT INTO identity_group (entity_type, representative_entity_id)
    VALUES (TG_ARGV[0], NEW.id)
    RETURNING id INTO group_id;
    INSERT INTO identity_group_member (identity_group_id, entity_type, entity_id, is_representative)
    VALUES (group_id, TG_ARGV[0], NEW.id, true);
    RETURN NEW;
END;
$$;
CREATE TRIGGER public_entity_identity_group AFTER INSERT ON public_entity FOR EACH ROW EXECUTE FUNCTION register_identity_group('public_entity');
CREATE TRIGGER author_identity_group AFTER INSERT ON author FOR EACH ROW EXECUTE FUNCTION register_identity_group('author');
CREATE TRIGGER amendment_identity_group AFTER INSERT ON amendment FOR EACH ROW EXECUTE FUNCTION register_identity_group('amendment');
CREATE TRIGGER allocation_identity_group AFTER INSERT ON allocation FOR EACH ROW EXECUTE FUNCTION register_identity_group('allocation');
CREATE TRIGGER instrument_identity_group AFTER INSERT ON instrument FOR EACH ROW EXECUTE FUNCTION register_identity_group('instrument');
CREATE TRIGGER financial_event_identity_group AFTER INSERT ON financial_event FOR EACH ROW EXECUTE FUNCTION register_identity_group('financial_event');

CREATE TABLE identity_alias (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type text NOT NULL CHECK (entity_type IN ('public_entity','author','amendment','allocation','instrument','financial_event')),
    entity_id uuid NOT NULL,
    identity_namespace text NOT NULL CHECK (identity_namespace = btrim(identity_namespace) AND identity_namespace <> '' AND length(identity_namespace) <= 128),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> '' AND length(external_key) <= 512),
    jurisdiction text CHECK (jurisdiction IS NULL OR (jurisdiction = btrim(jurisdiction) AND jurisdiction <> '' AND length(jurisdiction) <= 128)),
    budget_year integer CHECK (budget_year IS NULL OR budget_year BETWEEN 1800 AND 9999),
    evidence_observation_id uuid NOT NULL REFERENCES observation(id) ON DELETE RESTRICT,
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 1024),
    created_by text NOT NULL CHECK (created_by = btrim(created_by) AND created_by <> '' AND length(created_by) <= 255),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (entity_type <> 'amendment' OR ((jurisdiction IS NULL) = (budget_year IS NULL)))
);
CREATE UNIQUE INDEX uq_identity_alias_scoped_key
    ON identity_alias(entity_type, identity_namespace, external_key, jurisdiction, budget_year) NULLS NOT DISTINCT;
CREATE INDEX idx_identity_alias_entity ON identity_alias(entity_type, entity_id);
CREATE INDEX idx_identity_alias_evidence ON identity_alias(evidence_observation_id);

CREATE FUNCTION guard_identity_alias_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    observation_row observation%ROWTYPE;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'identity aliases are immutable; add a new resolution event to change identity'
            USING ERRCODE = '55000';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM identity_group_member
        WHERE entity_type = NEW.entity_type AND entity_id = NEW.entity_id
    ) THEN
        RAISE EXCEPTION 'identity alias target does not exist'
            USING ERRCODE = '23503', CONSTRAINT = 'identity_alias_target';
    END IF;
    SELECT * INTO observation_row FROM observation WHERE id = NEW.evidence_observation_id;
    IF NOT FOUND OR observation_row.visibility <> 'public' OR observation_row.tenant_id IS NOT NULL OR
       observation_row.entity_type NOT IN (NEW.entity_type, 'administrative_observation') OR
       COALESCE(observation_row.fields->>'identity_namespace', observation_row.fields->>'code_namespace',
                observation_row.fields->>'namespace') IS DISTINCT FROM NEW.identity_namespace OR
       COALESCE(observation_row.fields->>'identity_external_key', observation_row.fields->>'official_code',
                observation_row.fields->>'provisional_key', observation_row.fields->>'external_key',
                observation_row.fields->>'code') IS DISTINCT FROM NEW.external_key OR
       NULLIF(observation_row.fields->>'jurisdiction', '') IS DISTINCT FROM NEW.jurisdiction OR
       NULLIF(observation_row.fields->>'budget_year', '') IS DISTINCT FROM NEW.budget_year::text THEN
        RAISE EXCEPTION 'identity alias evidence must be public and prove the scoped alias'
            USING ERRCODE = '23514', CONSTRAINT = 'identity_alias_public_evidence';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER identity_alias_write_guard BEFORE INSERT OR UPDATE OR DELETE ON identity_alias
FOR EACH ROW EXECUTE FUNCTION guard_identity_alias_write();

CREATE TABLE identity_candidate (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type text NOT NULL CHECK (entity_type IN ('public_entity','author','amendment','allocation','instrument','financial_event')),
    left_entity_id uuid NOT NULL,
    right_entity_id uuid NOT NULL,
    reason_code text NOT NULL CHECK (reason_code ~ '^[a-z][a-z0-9_]{0,63}$'),
    signals jsonb NOT NULL CHECK (jsonb_typeof(signals) = 'array'),
    created_by text NOT NULL CHECK (created_by = btrim(created_by) AND created_by <> '' AND length(created_by) <= 255),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (left_entity_id < right_entity_id),
    FOREIGN KEY (entity_type, left_entity_id) REFERENCES identity_group_member(entity_type, entity_id) ON DELETE RESTRICT,
    FOREIGN KEY (entity_type, right_entity_id) REFERENCES identity_group_member(entity_type, entity_id) ON DELETE RESTRICT,
    UNIQUE (entity_type, left_entity_id, right_entity_id)
);

CREATE TABLE identity_candidate_decision (
    candidate_id uuid NOT NULL REFERENCES identity_candidate(id) ON DELETE RESTRICT,
    version bigint NOT NULL CHECK (version > 0),
    decision text NOT NULL CHECK (decision IN ('accepted','rejected')),
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 1024),
    decided_by text NOT NULL CHECK (decided_by = btrim(decided_by) AND decided_by <> '' AND length(decided_by) <= 255),
    request_id text NOT NULL CHECK (request_id ~ '^[a-f0-9]{32}$'),
    decided_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (candidate_id, version),
    UNIQUE (request_id)
);

CREATE TABLE assertion (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type text NOT NULL CHECK (entity_type IN ('public_entity','author','amendment','allocation','instrument','financial_event')),
    entity_id uuid NOT NULL,
    field text NOT NULL CHECK (field ~ '^[a-z][a-z0-9_]{0,127}$'),
    source_id text NOT NULL REFERENCES data_source(id) ON DELETE RESTRICT,
    source_record_key text NOT NULL CHECK (source_record_key = btrim(source_record_key) AND source_record_key <> '' AND length(source_record_key) <= 512),
    observation_id uuid NOT NULL REFERENCES observation(id) ON DELETE RESTRICT,
    supersedes_id uuid REFERENCES assertion(id) ON DELETE RESTRICT,
    value jsonb NOT NULL,
    observed_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (entity_type, entity_id) REFERENCES identity_group_member(entity_type, entity_id) ON DELETE RESTRICT,
    UNIQUE (entity_type, entity_id, field, observation_id)
);
CREATE INDEX idx_assertion_entity_field ON assertion(entity_type, entity_id, field, observed_at DESC);
CREATE INDEX idx_assertion_source_record ON assertion(source_id, source_record_key, field, observed_at DESC);
CREATE UNIQUE INDEX uq_assertion_single_retification ON assertion(supersedes_id) WHERE supersedes_id IS NOT NULL;

CREATE TABLE identity_precedence_policy (
    entity_type text NOT NULL CHECK (entity_type IN ('public_entity','author','amendment','allocation','instrument','financial_event')),
    field text NOT NULL CHECK (field ~ '^[a-z][a-z0-9_]{0,127}$'),
    policy_version bigint NOT NULL CHECK (policy_version > 0),
    source_id text NOT NULL REFERENCES data_source(id) ON DELETE RESTRICT,
    priority integer NOT NULL CHECK (priority BETWEEN 1 AND 1000000),
    effective_from timestamptz NOT NULL,
    effective_until timestamptz,
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 1024),
    created_by text NOT NULL CHECK (created_by = btrim(created_by) AND created_by <> '' AND length(created_by) <= 255),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (entity_type, field, policy_version, source_id, effective_from),
    CHECK (effective_until IS NULL OR effective_until > effective_from)
);

CREATE TABLE assertion_selection (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id text NOT NULL CHECK (request_id ~ '^[a-f0-9]{32}$'),
    entity_type text NOT NULL CHECK (entity_type IN ('public_entity','author','amendment','allocation','instrument','financial_event')),
    entity_id uuid NOT NULL,
    field text NOT NULL CHECK (field ~ '^[a-z][a-z0-9_]{0,127}$'),
    version bigint NOT NULL CHECK (version > 0),
    assertion_id uuid NOT NULL REFERENCES assertion(id) ON DELETE RESTRICT,
    policy_version bigint NOT NULL CHECK (policy_version > 0),
    as_of timestamptz NOT NULL,
    manual_override boolean NOT NULL DEFAULT false,
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 1024),
    conflicts jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(conflicts) = 'array'),
    selected_by text NOT NULL CHECK (selected_by = btrim(selected_by) AND selected_by <> '' AND length(selected_by) <= 255),
    selected_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (entity_type, entity_id) REFERENCES identity_group_member(entity_type, entity_id) ON DELETE RESTRICT,
    UNIQUE (request_id),
    UNIQUE (entity_type, entity_id, field, version)
);
CREATE INDEX idx_assertion_selection_current ON assertion_selection(entity_type, entity_id, field, version DESC);

CREATE TABLE identity_resolution_event (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id text NOT NULL CHECK (request_id ~ '^[a-f0-9]{32}$'),
    action text NOT NULL CHECK (action IN ('merge','split','alias_add')),
    entity_type text NOT NULL CHECK (entity_type IN ('public_entity','author','amendment','allocation','instrument','financial_event')),
    entity_id uuid,
    source_group_id uuid REFERENCES identity_group(id) ON DELETE RESTRICT,
    target_group_id uuid REFERENCES identity_group(id) ON DELETE RESTRICT,
    evidence_observation_id uuid NOT NULL REFERENCES observation(id) ON DELETE RESTRICT,
    rationale text NOT NULL CHECK (rationale = btrim(rationale) AND rationale <> '' AND length(rationale) <= 1024),
    actor text NOT NULL CHECK (actor = btrim(actor) AND actor <> '' AND length(actor) <= 255),
    details jsonb NOT NULL CHECK (jsonb_typeof(details) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (
        (action = 'merge' AND entity_id IS NOT NULL AND source_group_id IS NOT NULL AND target_group_id IS NOT NULL AND source_group_id <> target_group_id)
        OR (action IN ('split','alias_add') AND entity_id IS NOT NULL AND target_group_id IS NOT NULL)
    ),
    UNIQUE (request_id, action)
);
CREATE INDEX idx_identity_resolution_entity ON identity_resolution_event(entity_type, entity_id, created_at DESC);

CREATE TABLE identity_assertion_conflict (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_group_id uuid NOT NULL REFERENCES identity_group(id) ON DELETE RESTRICT,
    field text NOT NULL CHECK (field ~ '^[a-z][a-z0-9_]{0,127}$'),
    left_assertion_id uuid NOT NULL REFERENCES assertion(id) ON DELETE RESTRICT,
    right_assertion_id uuid NOT NULL REFERENCES assertion(id) ON DELETE RESTRICT,
    detected_at timestamptz NOT NULL DEFAULT now(),
    CHECK (left_assertion_id < right_assertion_id),
    UNIQUE (identity_group_id, field, left_assertion_id, right_assertion_id)
);
CREATE INDEX idx_identity_conflict_group_field ON identity_assertion_conflict(identity_group_id, field, detected_at DESC);

CREATE FUNCTION assert_identity_evidence_is_public(observation_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM observation
        WHERE id = observation_id AND visibility = 'public' AND tenant_id IS NULL
    )
$$;

CREATE FUNCTION guard_assertion_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    observation_row observation%ROWTYPE;
    superseded assertion%ROWTYPE;
    group_id uuid;
    current_group_id uuid;
    locked_group_id uuid;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'assertions are immutable; add a new observation and assertion to correct a value'
            USING ERRCODE = '55000';
    END IF;
    SELECT * INTO observation_row FROM observation WHERE id = NEW.observation_id;
    IF NOT FOUND OR observation_row.visibility <> 'public' OR observation_row.tenant_id IS NOT NULL OR
       observation_row.source_id <> NEW.source_id OR observation_row.external_key <> NEW.source_record_key OR
       observation_row.entity_type NOT IN (NEW.entity_type, 'administrative_observation') OR
       observation_row.fields -> NEW.field IS DISTINCT FROM NEW.value OR
       observation_row.observed_at <> NEW.observed_at THEN
        RAISE EXCEPTION 'assertion provenance does not match a public source observation'
            USING ERRCODE = '23514', CONSTRAINT = 'assertion_public_observation';
    END IF;
    IF NEW.supersedes_id IS NOT NULL THEN
        SELECT * INTO superseded FROM assertion WHERE id = NEW.supersedes_id;
        IF NOT FOUND OR superseded.entity_type <> NEW.entity_type OR superseded.entity_id <> NEW.entity_id OR
           superseded.field <> NEW.field OR superseded.source_id <> NEW.source_id OR
           superseded.source_record_key <> NEW.source_record_key OR NEW.observed_at <= superseded.observed_at THEN
            RAISE EXCEPTION 'retification must supersede an older assertion for the same source record and field'
                USING ERRCODE = '23514', CONSTRAINT = 'assertion_supersedes_scope';
        END IF;
    END IF;
    LOOP
        SELECT identity_group_id INTO group_id FROM identity_group_member
        WHERE entity_type = NEW.entity_type AND entity_id = NEW.entity_id;
        IF group_id IS NULL THEN
            RAISE EXCEPTION 'canonical entity has no identity group'
                USING ERRCODE = '23503', CONSTRAINT = 'assertion_identity_group';
        END IF;
        SELECT id INTO locked_group_id FROM identity_group WHERE id = group_id FOR UPDATE;
        IF locked_group_id IS NULL THEN
            RAISE EXCEPTION 'canonical entity identity group does not exist'
                USING ERRCODE = '23503', CONSTRAINT = 'assertion_identity_group';
        END IF;
        SELECT identity_group_id INTO current_group_id FROM identity_group_member
        WHERE entity_type = NEW.entity_type AND entity_id = NEW.entity_id;
        IF current_group_id IS NULL THEN
            RAISE EXCEPTION 'canonical entity has no identity group'
                USING ERRCODE = '23503', CONSTRAINT = 'assertion_identity_group';
        END IF;
        EXIT WHEN current_group_id = group_id;
    END LOOP;
    PERFORM pg_advisory_xact_lock(hashtextextended('identity-group:' || group_id::text, 0));
    PERFORM pg_advisory_xact_lock(hashtextextended('identity-assertions:' || group_id::text || ':' || NEW.field, 0));
    RETURN NEW;
END;
$$;
CREATE TRIGGER assertion_write_guard BEFORE INSERT OR UPDATE OR DELETE ON assertion
FOR EACH ROW EXECUTE FUNCTION guard_assertion_write();

CREATE FUNCTION record_identity_assertion_conflicts() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    group_id uuid;
BEGIN
    SELECT identity_group_id INTO group_id FROM identity_group_member
    WHERE entity_type = NEW.entity_type AND entity_id = NEW.entity_id;
    IF group_id IS NULL THEN
        RAISE EXCEPTION 'canonical entity has no identity group'
            USING ERRCODE = '23503', CONSTRAINT = 'assertion_identity_group';
    END IF;
    INSERT INTO identity_assertion_conflict (identity_group_id, field, left_assertion_id, right_assertion_id)
    SELECT group_id, NEW.field, LEAST(existing.id, NEW.id), GREATEST(existing.id, NEW.id)
    FROM assertion existing
    JOIN identity_group_member member ON member.entity_type = existing.entity_type AND member.entity_id = existing.entity_id
    WHERE member.identity_group_id = group_id
      AND existing.field = NEW.field
      AND existing.value <> 'null'::jsonb
      AND NEW.value <> 'null'::jsonb
      AND existing.value IS DISTINCT FROM NEW.value
    ON CONFLICT DO NOTHING;
    RETURN NEW;
END;
$$;
CREATE TRIGGER assertion_conflict_capture AFTER INSERT ON assertion
FOR EACH ROW EXECUTE FUNCTION record_identity_assertion_conflicts();

CREATE FUNCTION guard_identity_policy_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    latest_version bigint;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'precedence policies are immutable; publish a new policy version'
            USING ERRCODE = '55000';
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended(
        'identity-policy:' || NEW.entity_type || ':' || NEW.field || ':' || NEW.policy_version::text, 0));
    IF EXISTS (
        SELECT 1 FROM assertion_selection
        WHERE entity_type = NEW.entity_type AND field = NEW.field AND policy_version = NEW.policy_version
    ) THEN
        RAISE EXCEPTION 'a precedence policy version cannot change after its first selection'
            USING ERRCODE = '55000';
    END IF;
    SELECT COALESCE(MAX(policy_version), 0) INTO latest_version FROM identity_precedence_policy
    WHERE entity_type = NEW.entity_type AND field = NEW.field;
    IF NEW.policy_version < latest_version THEN
        RAISE EXCEPTION 'publish new precedence rules only at the latest policy version'
            USING ERRCODE = '55000';
    END IF;
    IF EXISTS (
        SELECT 1 FROM identity_precedence_policy existing
        WHERE existing.entity_type = NEW.entity_type AND existing.field = NEW.field
          AND existing.policy_version = NEW.policy_version AND existing.source_id = NEW.source_id
          AND tstzrange(existing.effective_from, existing.effective_until, '[)') &&
              tstzrange(NEW.effective_from, NEW.effective_until, '[)')
    ) THEN
        RAISE EXCEPTION 'precedence intervals for the same source and version may not overlap'
            USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER identity_policy_write_guard BEFORE INSERT OR UPDATE OR DELETE ON identity_precedence_policy
FOR EACH ROW EXECUTE FUNCTION guard_identity_policy_write();

CREATE FUNCTION guard_assertion_selection_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    chosen assertion%ROWTYPE;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'assertion selections are immutable; append a new selection version'
            USING ERRCODE = '55000';
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended(
        'identity-policy:' || NEW.entity_type || ':' || NEW.field || ':' || NEW.policy_version::text, 0));
    SELECT * INTO chosen FROM assertion WHERE id = NEW.assertion_id;
    IF NOT FOUND OR chosen.entity_type <> NEW.entity_type OR chosen.field <> NEW.field OR chosen.value = 'null'::jsonb OR
       chosen.observed_at > NEW.as_of OR
       NOT EXISTS (
           SELECT 1 FROM identity_group_member selected_member
           JOIN identity_group_member chosen_member
             ON selected_member.identity_group_id = chosen_member.identity_group_id
            AND selected_member.entity_type = chosen_member.entity_type
           WHERE selected_member.entity_type = NEW.entity_type AND selected_member.entity_id = NEW.entity_id
             AND chosen_member.entity_type = chosen.entity_type AND chosen_member.entity_id = chosen.entity_id
       ) OR EXISTS (
           SELECT 1 FROM assertion newer
           JOIN identity_group_member newer_member
             ON newer_member.entity_type = newer.entity_type AND newer_member.entity_id = newer.entity_id
           JOIN identity_group_member selected_member
             ON selected_member.identity_group_id = newer_member.identity_group_id
            AND selected_member.entity_type = newer_member.entity_type
           WHERE selected_member.entity_type = NEW.entity_type AND selected_member.entity_id = NEW.entity_id
             AND newer.field = NEW.field AND newer.source_id = chosen.source_id
             AND newer.source_record_key = chosen.source_record_key AND newer.observed_at <= NEW.as_of
             AND (newer.observed_at > chosen.observed_at OR
                  (newer.observed_at = chosen.observed_at AND newer.id > chosen.id))
       ) OR NOT EXISTS (
           SELECT 1 FROM identity_precedence_policy policy
           WHERE policy.entity_type = NEW.entity_type AND policy.field = NEW.field
             AND policy.policy_version = NEW.policy_version
       ) THEN
        RAISE EXCEPTION 'selection must point to a non-null assertion in the same identity group and known policy version'
            USING ERRCODE = '23514', CONSTRAINT = 'assertion_selection_scope';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER assertion_selection_write_guard BEFORE INSERT OR UPDATE OR DELETE ON assertion_selection
FOR EACH ROW EXECUTE FUNCTION guard_assertion_selection_write();

CREATE FUNCTION guard_identity_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'identity resolution history is append-only'
            USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER identity_candidate_write_guard BEFORE UPDATE OR DELETE ON identity_candidate
FOR EACH ROW EXECUTE FUNCTION guard_identity_append_only();
CREATE TRIGGER identity_candidate_decision_write_guard BEFORE UPDATE OR DELETE ON identity_candidate_decision
FOR EACH ROW EXECUTE FUNCTION guard_identity_append_only();
CREATE TRIGGER identity_resolution_event_write_guard BEFORE UPDATE OR DELETE ON identity_resolution_event
FOR EACH ROW EXECUTE FUNCTION guard_identity_append_only();
CREATE TRIGGER identity_assertion_conflict_write_guard BEFORE UPDATE OR DELETE ON identity_assertion_conflict
FOR EACH ROW EXECUTE FUNCTION guard_identity_append_only();

CREATE VIEW identity_group_summary AS
SELECT identity_group.id AS identity_group_id, identity_group.entity_type, identity_group.representative_entity_id,
       identity_group.version, count(identity_group_member.entity_id)::integer AS member_count
FROM identity_group
JOIN identity_group_member ON identity_group_member.identity_group_id = identity_group.id
WHERE identity_group.status = 'active'
GROUP BY identity_group.id, identity_group.entity_type, identity_group.representative_entity_id, identity_group.version;

CREATE VIEW identity_current_selection AS
SELECT DISTINCT ON (member.identity_group_id, selection.field)
       selection.id, member.identity_group_id, selection.entity_type, selection.entity_id, selection.field,
       selection.version, selection.assertion_id, selection.policy_version, selection.as_of,
       selection.manual_override, selection.rationale, selection.selected_by, selection.selected_at
FROM assertion_selection selection
JOIN identity_group_member member ON member.entity_type = selection.entity_type AND member.entity_id = selection.entity_id
JOIN identity_group active_group ON active_group.id = member.identity_group_id AND active_group.status = 'active'
ORDER BY member.identity_group_id, selection.field, member.is_representative DESC, selection.version DESC, selection.selected_at DESC;

CREATE VIEW identity_current_conflict AS
SELECT DISTINCT conflict.id, conflict.identity_group_id, conflict.field,
       conflict.left_assertion_id, conflict.right_assertion_id, conflict.detected_at
FROM identity_assertion_conflict conflict
JOIN assertion left_assertion ON left_assertion.id = conflict.left_assertion_id
JOIN assertion right_assertion ON right_assertion.id = conflict.right_assertion_id
JOIN identity_group_member left_member ON left_member.entity_type = left_assertion.entity_type AND left_member.entity_id = left_assertion.entity_id
JOIN identity_group_member right_member ON right_member.entity_type = right_assertion.entity_type AND right_member.entity_id = right_assertion.entity_id
WHERE left_member.identity_group_id = conflict.identity_group_id
  AND right_member.identity_group_id = conflict.identity_group_id
  AND left_assertion.value <> 'null'::jsonb AND right_assertion.value <> 'null'::jsonb
  AND left_assertion.value IS DISTINCT FROM right_assertion.value
  AND NOT EXISTS (
      SELECT 1 FROM assertion newer
      JOIN identity_group_member newer_member ON newer_member.entity_type = newer.entity_type AND newer_member.entity_id = newer.entity_id
      WHERE newer_member.identity_group_id = conflict.identity_group_id
        AND newer.entity_type = left_assertion.entity_type AND newer.field = left_assertion.field
        AND newer.source_id = left_assertion.source_id AND newer.source_record_key = left_assertion.source_record_key
        AND (newer.observed_at > left_assertion.observed_at OR
             (newer.observed_at = left_assertion.observed_at AND newer.id > left_assertion.id))
  )
  AND NOT EXISTS (
      SELECT 1 FROM assertion newer
      JOIN identity_group_member newer_member ON newer_member.entity_type = newer.entity_type AND newer_member.entity_id = newer.entity_id
      WHERE newer_member.identity_group_id = conflict.identity_group_id
        AND newer.entity_type = right_assertion.entity_type AND newer.field = right_assertion.field
        AND newer.source_id = right_assertion.source_id AND newer.source_record_key = right_assertion.source_record_key
        AND (newer.observed_at > right_assertion.observed_at OR
             (newer.observed_at = right_assertion.observed_at AND newer.id > right_assertion.id))
  );

GRANT SELECT, INSERT, UPDATE ON identity_group, identity_group_member TO recursos_app;
GRANT SELECT, INSERT ON identity_alias, identity_candidate, identity_candidate_decision, assertion,
    identity_precedence_policy, assertion_selection, identity_resolution_event, identity_assertion_conflict TO recursos_app;
GRANT SELECT ON identity_group_summary, identity_current_selection, identity_current_conflict TO recursos_app;

INSERT INTO schema_migrations (version) VALUES (9);

COMMIT;
