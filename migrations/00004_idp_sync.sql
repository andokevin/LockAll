-- +goose Up
-- M2 : projection vers l'IdP (Authentik) par outbox transactionnelle.

-- État du provisionnement IdP de chaque tenant.
ALTER TABLE tenants
    ADD COLUMN idp_status     text NOT NULL DEFAULT 'pending' CHECK (idp_status IN ('pending', 'ready', 'failed')),
    ADD COLUMN idp_issuer     text,
    ADD COLUMN idp_client_id  text,
    ADD COLUMN idp_error      text,
    ADD COLUMN idp_synced_at  timestamptz;

-- Version des droits d'un utilisateur : incrémentée à chaque changement qui
-- modifie ses Zone Claims. Elle est copiée dans le jeton (claim zv), ce qui
-- permet de détecter un jeton porteur de droits périmés.
ALTER TABLE users ADD COLUMN rights_version bigint NOT NULL DEFAULT 1;

-- Outbox : écrite dans la même transaction que le changement métier, lue par
-- le worker de synchronisation. Ne contient que des identifiants (aucune
-- donnée personnelle). Table technique SANS RLS : le worker la traite tous
-- tenants confondus. Exception documentée dans l'ADR-0003 et TestRLSCatalog.
CREATE TABLE idp_outbox (
    id            bigserial PRIMARY KEY,
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    kind          text NOT NULL CHECK (kind IN ('tenant.provision', 'user.sync', 'user.expire')),
    aggregate_id  uuid NOT NULL,
    not_before    timestamptz NOT NULL DEFAULT now(),
    attempts      int NOT NULL DEFAULT 0,
    locked_until  timestamptz,
    last_error    text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    processed_at  timestamptz
);
CREATE INDEX idp_outbox_pending ON idp_outbox (not_before, id) WHERE processed_at IS NULL;
COMMENT ON TABLE idp_outbox IS 'File technique (identifiants uniquement) traitée par le worker IdP, sans RLS : voir ADR-0003.';

GRANT SELECT, INSERT, UPDATE ON idp_outbox TO fanalahidy_app;
GRANT USAGE ON SEQUENCE idp_outbox_id_seq TO fanalahidy_app;

-- +goose Down
DROP TABLE idp_outbox;
ALTER TABLE users DROP COLUMN rights_version;
ALTER TABLE tenants
    DROP COLUMN idp_status, DROP COLUMN idp_issuer, DROP COLUMN idp_client_id,
    DROP COLUMN idp_error, DROP COLUMN idp_synced_at;
