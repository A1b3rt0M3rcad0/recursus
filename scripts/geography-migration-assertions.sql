DO $$
BEGIN
    IF (SELECT MAX(version) FROM schema_migrations) <> 2 THEN
        RAISE EXCEPTION 'geography migration did not advance schema to version 2';
    END IF;
END;
$$;

INSERT INTO municipality (ibge, uf, name) VALUES
    ('4207304', 'SC', 'Imbituba'),
    ('9999991', 'SC', 'Santa Clara'),
    ('9999992', 'RS', 'Santa Clara');

INSERT INTO municipality_alias (municipality_ibge, alias) VALUES
    ('9999991', 'Santa Clara do Sul'),
    ('9999992', 'Santa Clara do Sul');

DO $$
BEGIN
    BEGIN
        INSERT INTO municipality_alias (municipality_ibge, alias)
        VALUES ('9999991', 'SANTA CLARA DO SUL');
        RAISE EXCEPTION 'same-municipality case-insensitive alias duplicate was accepted';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO municipality (ibge, uf, name) VALUES ('420730', 'SC', 'Imbituba');
        RAISE EXCEPTION 'invalid IBGE code was accepted';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO municipality (ibge, uf, name) VALUES ('9999993', 'ZZ', 'Invalid UF');
        RAISE EXCEPTION 'invalid UF was accepted';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;
END;
$$;

INSERT INTO tenant (name, municipality_ibge) VALUES
    ('Tenant A', '4207304'),
    ('Tenant B', '4207304');

INSERT INTO public_entity (identity_namespace, external_key, name, municipality_ibge) VALUES
    ('sc:public-entity', 'prefeitura', 'Prefeitura', '4207304'),
    ('federal:public-entity', 'prefeitura', 'Prefeitura', '4207304'),
    ('sc:public-entity', 'camara', 'Câmara', '4207304'),
    ('source:entity', '42', 'Plain key', '4207304'),
    ('source:entity', ' 42 ', 'Spaced key', '4207304');

DO $$
BEGIN
    IF (SELECT COUNT(*) FROM public_entity WHERE identity_namespace = 'source:entity' AND external_key IN ('42', ' 42 ')) <> 2 THEN
        RAISE EXCEPTION 'external keys were not preserved exactly';
    END IF;
END;
$$;

INSERT INTO public_entity_alias (identity_namespace, entity_id, alias)
SELECT identity_namespace, id, 'Prefeitura de Santa Clara'
FROM public_entity
WHERE identity_namespace = 'sc:public-entity';

INSERT INTO public_entity_alias (identity_namespace, entity_id, alias)
SELECT identity_namespace, id, 'Identidade compartilhada'
FROM public_entity
WHERE identity_namespace = 'sc:public-entity';

DO $$
BEGIN
    BEGIN
        INSERT INTO public_entity (identity_namespace, external_key, name)
        VALUES ('sc:public-entity', 'prefeitura', 'Duplicate');
        RAISE EXCEPTION 'duplicate public entity namespace/key was accepted';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO public_entity_alias (identity_namespace, entity_id, alias)
        SELECT identity_namespace, id, 'PREFEITURA DE SANTA CLARA'
        FROM public_entity
        WHERE identity_namespace = 'sc:public-entity' AND external_key = 'prefeitura';
        RAISE EXCEPTION 'same-entity normalized alias duplicate was accepted';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO public_entity_alias (identity_namespace, entity_id, alias)
        SELECT 'sc:public-entity', id, 'Wrong namespace'
        FROM public_entity
        WHERE identity_namespace = 'federal:public-entity' AND external_key = 'prefeitura';
        RAISE EXCEPTION 'cross-namespace public entity reference was accepted';
    EXCEPTION WHEN foreign_key_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO tenant (name, municipality_ibge) VALUES ('Unknown municipality tenant', '0000000');
        RAISE EXCEPTION 'tenant with unknown municipality was accepted';
    EXCEPTION WHEN foreign_key_violation THEN
        NULL;
    END;
END;
$$;

INSERT INTO author (identity_namespace, external_key, kind, name) VALUES
    ('sc:author:2024', '17', 'person', 'João Silva'),
    ('sc:author:2024', '18', 'person', 'João Silva'),
    ('federal:author:2024', '17', 'person', 'João Silva'),
    ('source:author', '42', 'person', 'Plain key'),
    ('source:author', ' 42 ', 'person', 'Spaced key');

DO $$
BEGIN
    IF (SELECT COUNT(*) FROM author WHERE identity_namespace = 'source:author' AND external_key IN ('42', ' 42 ')) <> 2 THEN
        RAISE EXCEPTION 'author external keys were not preserved exactly';
    END IF;
END;
$$;

INSERT INTO author_alias (identity_namespace, author_id, alias)
SELECT identity_namespace, id, 'João Silva'
FROM author
WHERE identity_namespace = 'sc:author:2024';

DO $$
BEGIN
    BEGIN
        INSERT INTO author (identity_namespace, external_key, kind, name)
        VALUES ('sc:author:2024', '17', 'person', 'Duplicate');
        RAISE EXCEPTION 'duplicate author namespace/key was accepted';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO author_alias (identity_namespace, author_id, alias)
        SELECT identity_namespace, id, 'JOÃO SILVA'
        FROM author
        WHERE identity_namespace = 'sc:author:2024' AND external_key = '17';
        RAISE EXCEPTION 'same-author normalized alias duplicate was accepted';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO author_alias (identity_namespace, author_id, alias)
        SELECT 'sc:author:2024', id, 'Wrong namespace'
        FROM author
        WHERE identity_namespace = 'federal:author:2024' AND external_key = '17';
        RAISE EXCEPTION 'cross-namespace author reference was accepted';
    EXCEPTION WHEN foreign_key_violation THEN
        NULL;
    END;
END;
$$;
