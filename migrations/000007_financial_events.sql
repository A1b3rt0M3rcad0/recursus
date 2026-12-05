BEGIN;

CREATE TABLE financial_transfer (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace = btrim(namespace) AND namespace <> '' AND length(namespace) <= 128),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> '' AND length(external_key) <= 512),
    instrument_id uuid REFERENCES instrument(id) ON DELETE RESTRICT,
    sender_entity_id uuid REFERENCES public_entity(id) ON DELETE RESTRICT,
    receiver_entity_id uuid REFERENCES public_entity(id) ON DELETE RESTRICT,
    transfer_date date,
    source_observation_id uuid REFERENCES observation(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    currency text NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    reverses_id uuid,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (namespace, id),
    UNIQUE (namespace, external_key),
    FOREIGN KEY (namespace, reverses_id) REFERENCES financial_transfer(namespace, id) ON DELETE RESTRICT,
    CHECK (reverses_id IS NULL OR reverses_id <> id),
    CHECK (sender_entity_id IS NULL OR receiver_entity_id IS NULL OR sender_entity_id <> receiver_entity_id)
);
CREATE INDEX idx_financial_transfer_instrument_date ON financial_transfer(instrument_id, transfer_date);

CREATE TABLE financial_event (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace = btrim(namespace) AND namespace <> '' AND length(namespace) <= 128),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> '' AND length(external_key) <= 512),
    stage text NOT NULL CHECK (stage IN ('planned','committed','liquidated','paid','received','reversed','unknown')),
    phase text NOT NULL CHECK (phase IN ('origin','local')),
    transfer_id uuid REFERENCES financial_transfer(id) ON DELETE RESTRICT,
    entity_id uuid REFERENCES public_entity(id) ON DELETE RESTRICT,
    instrument_id uuid REFERENCES instrument(id) ON DELETE RESTRICT,
    event_date date,
    source_observation_id uuid REFERENCES observation(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount >= 0),
    currency text NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    reverses_id uuid,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (namespace, id),
    UNIQUE (namespace, external_key, stage, phase),
    FOREIGN KEY (namespace, reverses_id) REFERENCES financial_event(namespace, id) ON DELETE RESTRICT,
    CHECK (reverses_id IS NULL OR reverses_id <> id),
    CHECK ((stage = 'reversed') = (reverses_id IS NOT NULL)),
    CHECK (stage <> 'reversed' OR amount > 0)
);
CREATE INDEX idx_financial_event_scope_date ON financial_event(instrument_id, phase, stage, event_date);
CREATE INDEX idx_financial_event_reversal ON financial_event(reverses_id) WHERE reverses_id IS NOT NULL;

CREATE TABLE financial_attribution (
    event_id uuid NOT NULL REFERENCES financial_event(id) ON DELETE RESTRICT,
    allocation_id uuid NOT NULL REFERENCES allocation(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    evidence_observation_id uuid REFERENCES observation(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, allocation_id)
);
CREATE INDEX idx_financial_attribution_allocation ON financial_attribution(allocation_id, event_id);

CREATE TABLE financial_coverage (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace = btrim(namespace) AND namespace <> '' AND length(namespace) <= 128),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> '' AND length(external_key) <= 512),
    instrument_id uuid NOT NULL REFERENCES instrument(id) ON DELETE RESTRICT,
    allocation_id uuid NOT NULL REFERENCES allocation(id) ON DELETE RESTRICT,
    phase text NOT NULL CHECK (phase IN ('origin','local')),
    stage text NOT NULL CHECK (stage IN ('planned','committed','liquidated','paid','received','unknown')),
    period_start date NOT NULL,
    period_end date NOT NULL,
    completeness text NOT NULL CHECK (completeness IN ('complete','partial','unknown')),
    observed_at timestamptz NOT NULL,
    source_observation_id uuid REFERENCES observation(id) ON DELETE RESTRICT,
    UNIQUE (namespace, external_key),
    CHECK (period_end >= period_start)
);
CREATE INDEX idx_financial_coverage_scope ON financial_coverage(instrument_id, allocation_id, phase, stage, period_start, period_end, observed_at DESC);

-- Transaction-scoped advisory locks guard cross-row totals without granting UPDATE on financial records.
CREATE FUNCTION guard_financial_transfer_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    original financial_transfer%ROWTYPE;
    reversed_total numeric(20,2);
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'financial transfers are append-only; insert a reversal to correct one'
            USING ERRCODE = '55000';
    END IF;
    IF NEW.reverses_id IS NULL THEN
        RETURN NEW;
    END IF;

    PERFORM pg_advisory_xact_lock(hashtextextended('financial-transfer:' || NEW.reverses_id::text, 0));
    SELECT * INTO original FROM financial_transfer
    WHERE namespace = NEW.namespace AND id = NEW.reverses_id;
    IF NOT FOUND OR original.reverses_id IS NOT NULL OR
       NEW.instrument_id IS DISTINCT FROM original.instrument_id OR
       NEW.sender_entity_id IS DISTINCT FROM original.receiver_entity_id OR
       NEW.receiver_entity_id IS DISTINCT FROM original.sender_entity_id THEN
        RAISE EXCEPTION 'transfer reversal must reference one original transfer and reverse its direction'
            USING ERRCODE = '23514', CONSTRAINT = 'financial_transfer_reversal_reference';
    END IF;
    SELECT COALESCE(sum(amount), 0) INTO reversed_total
    FROM financial_transfer WHERE reverses_id = original.id;
    IF reversed_total + NEW.amount > original.amount THEN
        RAISE EXCEPTION 'transfer reversals exceed the original amount'
            USING ERRCODE = '23514', CONSTRAINT = 'financial_transfer_reversal_limit';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER financial_transfer_write_guard
BEFORE INSERT OR UPDATE OR DELETE ON financial_transfer
FOR EACH ROW EXECUTE FUNCTION guard_financial_transfer_write();

CREATE FUNCTION guard_financial_event_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    original financial_event%ROWTYPE;
    reversed_total numeric(20,2);
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'financial events are append-only; insert a reversal to correct one'
            USING ERRCODE = '55000';
    END IF;
    IF NEW.reverses_id IS NULL THEN
        RETURN NEW;
    END IF;

    PERFORM pg_advisory_xact_lock(hashtextextended('financial-event:' || NEW.reverses_id::text, 0));
    SELECT * INTO original FROM financial_event
    WHERE namespace = NEW.namespace AND id = NEW.reverses_id;
    IF NOT FOUND OR original.stage = 'reversed' OR NEW.phase <> original.phase OR
       NEW.instrument_id IS DISTINCT FROM original.instrument_id THEN
        RAISE EXCEPTION 'event reversal must reference an original event in the same phase and instrument'
            USING ERRCODE = '23514', CONSTRAINT = 'financial_event_reversal_reference';
    END IF;
    SELECT COALESCE(sum(amount), 0) INTO reversed_total
    FROM financial_event WHERE reverses_id = original.id;
    IF reversed_total + NEW.amount > original.amount THEN
        RAISE EXCEPTION 'event reversals exceed the original amount'
            USING ERRCODE = '23514', CONSTRAINT = 'financial_event_reversal_limit';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER financial_event_write_guard
BEFORE INSERT OR UPDATE OR DELETE ON financial_event
FOR EACH ROW EXECUTE FUNCTION guard_financial_event_write();

CREATE FUNCTION guard_financial_attribution_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    event_record financial_event%ROWTYPE;
    original financial_event%ROWTYPE;
    allocation_amount numeric(20,2);
    event_attributed numeric(20,2);
    original_attributed numeric(20,2);
    already_reversed numeric(20,2);
    allocation_attributed numeric(20,2);
    effective_stage text;
    effective_phase text;
    signed_amount numeric(20,2);
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION 'financial attributions are append-only; insert a reversal attribution to correct one'
            USING ERRCODE = '55000';
    END IF;

    PERFORM pg_advisory_xact_lock(hashtextextended('financial-event:' || NEW.event_id::text, 0));
    SELECT * INTO event_record FROM financial_event WHERE id = NEW.event_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'financial event not found' USING ERRCODE = '23503';
    END IF;
    effective_stage := event_record.stage;
    effective_phase := event_record.phase;
    signed_amount := NEW.amount;

    IF event_record.reverses_id IS NOT NULL THEN
        PERFORM pg_advisory_xact_lock(hashtextextended('financial-event:' || event_record.reverses_id::text, 0));
        SELECT * INTO original FROM financial_event WHERE id = event_record.reverses_id;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'reversed financial event not found' USING ERRCODE = '23503';
        END IF;
        SELECT amount INTO original_attributed FROM financial_attribution
        WHERE event_id = original.id AND allocation_id = NEW.allocation_id;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'reversal attribution must match an original allocation'
                USING ERRCODE = '23514', CONSTRAINT = 'financial_attribution_reversal_reference';
        END IF;
        SELECT COALESCE(sum(a.amount), 0) INTO already_reversed
        FROM financial_attribution a JOIN financial_event e ON e.id = a.event_id
        WHERE e.reverses_id = original.id AND a.allocation_id = NEW.allocation_id;
        IF already_reversed + NEW.amount > original_attributed THEN
            RAISE EXCEPTION 'reversal attributions exceed the original allocation amount'
                USING ERRCODE = '23514', CONSTRAINT = 'financial_attribution_reversal_limit';
        END IF;
        effective_stage := original.stage;
        effective_phase := original.phase;
        signed_amount := -NEW.amount;
    END IF;

    PERFORM pg_advisory_xact_lock(hashtextextended('financial-allocation:' || NEW.allocation_id::text, 0));
    SELECT allocated_amount INTO allocation_amount FROM allocation WHERE id = NEW.allocation_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'allocation not found' USING ERRCODE = '23503';
    END IF;
    SELECT COALESCE(sum(amount), 0) INTO event_attributed
    FROM financial_attribution WHERE event_id = event_record.id;
    IF event_attributed + NEW.amount > event_record.amount THEN
        RAISE EXCEPTION 'event attributions exceed the event amount'
            USING ERRCODE = '23514', CONSTRAINT = 'financial_attribution_event_limit';
    END IF;

    IF allocation_amount IS NOT NULL THEN
        SELECT COALESCE(sum(CASE WHEN e.reverses_id IS NULL THEN a.amount ELSE -a.amount END), 0)
        INTO allocation_attributed
        FROM financial_attribution a
        JOIN financial_event e ON e.id = a.event_id
        LEFT JOIN financial_event original_event ON original_event.id = e.reverses_id
        WHERE a.allocation_id = NEW.allocation_id
          AND COALESCE(original_event.phase, e.phase) = effective_phase
          AND COALESCE(original_event.stage, e.stage) = effective_stage;
        IF allocation_attributed + signed_amount > allocation_amount THEN
            RAISE EXCEPTION 'financial attribution exceeds allocation amount for this phase and stage'
                USING ERRCODE = '23514', CONSTRAINT = 'financial_attribution_allocation_ceiling';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER financial_attribution_write_guard
BEFORE INSERT OR UPDATE OR DELETE ON financial_attribution
FOR EACH ROW EXECUTE FUNCTION guard_financial_attribution_write();

CREATE FUNCTION validate_financial_event_attribution_net() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    event_id uuid;
    original_id uuid;
    original_amount numeric(20,2);
    reversed_amount numeric(20,2);
    net_attributed numeric(20,2);
BEGIN
    IF TG_TABLE_NAME = 'financial_event' THEN
        event_id := NEW.id;
    ELSE
        event_id := NEW.event_id;
    END IF;

    SELECT COALESCE(reverses_id, id) INTO original_id FROM financial_event WHERE id = event_id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    SELECT amount INTO original_amount FROM financial_event WHERE id = original_id;
    SELECT COALESCE(sum(amount), 0) INTO reversed_amount FROM financial_event WHERE reverses_id = original_id;
    SELECT COALESCE(sum(CASE WHEN e.reverses_id IS NULL THEN a.amount ELSE -a.amount END), 0)
    INTO net_attributed
    FROM financial_attribution a JOIN financial_event e ON e.id = a.event_id
    WHERE e.id = original_id OR e.reverses_id = original_id;

    IF net_attributed > original_amount - reversed_amount THEN
        RAISE EXCEPTION 'net financial attributions exceed the event after reversals'
            USING ERRCODE = '23514', CONSTRAINT = 'financial_attribution_net_event_limit';
    END IF;
    RETURN NULL;
END;
$$;
CREATE CONSTRAINT TRIGGER financial_event_attribution_net_guard
AFTER INSERT ON financial_event DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION validate_financial_event_attribution_net();
CREATE CONSTRAINT TRIGGER financial_attribution_net_guard
AFTER INSERT ON financial_attribution DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION validate_financial_event_attribution_net();

GRANT SELECT, INSERT ON financial_transfer, financial_event, financial_attribution, financial_coverage TO recursos_app;

INSERT INTO schema_migrations (version) VALUES (7);

COMMIT;
