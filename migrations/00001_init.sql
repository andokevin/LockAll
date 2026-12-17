-- +goose Up
-- Socle : extensions, fonction du tenant courant, registre des tenants.
-- Les tables sont créées par fanalahidy_migrator (propriétaire). L'application
-- se connecte avec fanalahidy_app : NOSUPERUSER, NOBYPASSRLS, non propriétaire.

CREATE EXTENSION IF NOT EXISTS ltree;
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Tenant courant, positionné par WithTenantTx via set_config('app.tenant_id', ..., true).
-- nullif gère le cas où la variable a été remise à '' en fin de transaction :
-- sans tenant, la fonction renvoie NULL et aucune politique RLS ne correspond.
CREATE FUNCTION app_current_tenant() RETURNS uuid
    LANGUAGE sql STABLE
AS $$ SELECT nullif(current_setting('app.tenant_id', true), '')::uuid $$;

-- Registre global des tenants (sans tenant_id : ce n'est pas une donnée d'un tenant).
-- Il n'est accessible qu'aux endpoints super-admin et à la résolution du tenant.
CREATE TABLE tenants (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug        text NOT NULL UNIQUE CHECK (slug ~ '^[a-z][a-z0-9-]{1,38}[a-z0-9]$'),
    name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    settings    jsonb NOT NULL DEFAULT '{}'::jsonb,
    branding    jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

GRANT USAGE ON SCHEMA public TO fanalahidy_app;
GRANT SELECT, INSERT, UPDATE ON tenants TO fanalahidy_app;
GRANT EXECUTE ON FUNCTION app_current_tenant() TO fanalahidy_app;

-- +goose Down
DROP TABLE tenants;
DROP FUNCTION app_current_tenant();
