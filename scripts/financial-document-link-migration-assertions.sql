DO $$
DECLARE
    definition text;
BEGIN
    SELECT pg_get_constraintdef(oid)
    INTO definition
    FROM pg_constraint
    WHERE conrelid = 'document_link'::regclass
      AND conname = 'document_link_entity_type_check';

    IF definition IS NULL
       OR position('transfer' IN definition) = 0
       OR position('financial_event' IN definition) = 0 THEN
        RAISE EXCEPTION 'document_link must accept transfer and financial_event evidence';
    END IF;
END;
$$;
