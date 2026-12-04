BEGIN;

CREATE TABLE municipality (
    ibge text PRIMARY KEY CHECK (ibge ~ '^[0-9]{7}$'),
    uf text NOT NULL CHECK (uf IN ('AC','AL','AP','AM','BA','CE','DF','ES','GO','MA','MT','MS','MG','PA','PB','PR','PE','PI','RJ','RN','RS','RO','RR','SC','SP','SE','TO')),
    name text NOT NULL CHECK (name = btrim(name) AND name <> '')
);

CREATE TABLE municipality_alias (
    municipality_ibge text NOT NULL REFERENCES municipality(ibge) ON DELETE CASCADE,
    alias text NOT NULL CHECK (alias = btrim(alias) AND alias <> ''),
    PRIMARY KEY (municipality_ibge, alias)
);
CREATE UNIQUE INDEX uq_municipality_alias_normalized
    ON municipality_alias (municipality_ibge, lower(btrim(alias)));

CREATE TABLE tenant (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (name = btrim(name) AND name <> ''),
    municipality_ibge text REFERENCES municipality(ibge)
);

CREATE TABLE public_entity (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_namespace text NOT NULL CHECK (identity_namespace = btrim(identity_namespace) AND identity_namespace <> ''),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> ''),
    cnpj text CHECK (cnpj IS NULL OR cnpj ~ '^[0-9]{14}$'),
    name text NOT NULL CHECK (name = btrim(name) AND name <> ''),
    municipality_ibge text REFERENCES municipality(ibge),
    UNIQUE (identity_namespace, external_key),
    UNIQUE (identity_namespace, id)
);

CREATE TABLE public_entity_alias (
    identity_namespace text NOT NULL,
    entity_id uuid NOT NULL,
    alias text NOT NULL CHECK (alias = btrim(alias) AND alias <> ''),
    FOREIGN KEY (identity_namespace, entity_id)
        REFERENCES public_entity(identity_namespace, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_public_entity_alias_normalized
    ON public_entity_alias (identity_namespace, entity_id, lower(btrim(alias)));

CREATE TABLE author (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_namespace text NOT NULL CHECK (identity_namespace = btrim(identity_namespace) AND identity_namespace <> ''),
    external_key text NOT NULL CHECK (external_key = btrim(external_key) AND external_key <> ''),
    kind text NOT NULL CHECK (kind = btrim(kind) AND kind <> ''),
    name text NOT NULL CHECK (name = btrim(name) AND name <> ''),
    UNIQUE (identity_namespace, external_key),
    UNIQUE (identity_namespace, id)
);

CREATE TABLE author_alias (
    identity_namespace text NOT NULL,
    author_id uuid NOT NULL,
    alias text NOT NULL CHECK (alias = btrim(alias) AND alias <> ''),
    FOREIGN KEY (identity_namespace, author_id)
        REFERENCES author(identity_namespace, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_author_alias_normalized
    ON author_alias (identity_namespace, author_id, lower(btrim(alias)));

INSERT INTO schema_migrations (version) VALUES (2);

COMMIT;
