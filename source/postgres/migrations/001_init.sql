-- nickguard rule source schema: rule table, version table and triggers.

CREATE TABLE IF NOT EXISTS "nickguard_rules" (
    id          bigserial   PRIMARY KEY,
    pattern     text        NOT NULL,
    action      text        NOT NULL
        CHECK (upper(btrim(action)) IN ('BLOCK', 'REVIEW', 'RESERVED', 'ALLOW', 'OFF', 'CANDIDATE')),
    match       text        NOT NULL
        CHECK (upper(btrim(match)) IN ('EXACT', 'TOKEN', 'PREFIX', 'SUFFIX', 'CONTAINS')),
    category    text        NOT NULL DEFAULT '',
    locale      text        NOT NULL DEFAULT '',
    severity    smallint    NOT NULL DEFAULT 0
        CHECK (severity BETWEEN 0 AND 3),
    source      text,
    source_url  text,
    attribution text,
    enabled     boolean     NOT NULL DEFAULT true,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (locale, pattern, match)
);

CREATE TABLE IF NOT EXISTS "nickguard_rules_version" (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    version   bigint  NOT NULL DEFAULT 0
);

INSERT INTO "nickguard_rules_version" (singleton, version) VALUES (true, 0)
ON CONFLICT (singleton) DO NOTHING;

CREATE OR REPLACE FUNCTION "nickguard_rules_bump"() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v bigint;
BEGIN
    UPDATE "nickguard_rules_version" SET version = version + 1 RETURNING version INTO v;
    PERFORM pg_notify('nickguard_rules', v::text);
    RETURN NULL;
END;
$$;

DROP TRIGGER IF EXISTS "nickguard_rules_bump" ON "nickguard_rules";
CREATE TRIGGER "nickguard_rules_bump"
    AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON "nickguard_rules"
    FOR EACH STATEMENT EXECUTE FUNCTION "nickguard_rules_bump"();

CREATE OR REPLACE FUNCTION "nickguard_rules_touch"() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS "nickguard_rules_touch" ON "nickguard_rules";
CREATE TRIGGER "nickguard_rules_touch"
    BEFORE UPDATE ON "nickguard_rules"
    FOR EACH ROW EXECUTE FUNCTION "nickguard_rules_touch"();
