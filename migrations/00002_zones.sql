-- +goose Up
-- Types de zones (hiérarchie configurable par tenant) et zones (arbre ltree).
-- Les clés étrangères composites (tenant_id, id) garantissent au niveau base
-- qu'une zone ne peut référencer qu'un type ou un parent du même tenant.

CREATE TABLE zone_types (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    key             text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,39}$'),
    label           text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 100),
    parent_type_id  uuid,
    level           int  NOT NULL CHECK (level BETWEEN 1 AND 10),
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, key),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, parent_type_id) REFERENCES zone_types (tenant_id, id) ON DELETE RESTRICT
);

CREATE TABLE zones (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    type_id     uuid NOT NULL,
    parent_id   uuid,
    path        ltree NOT NULL,
    name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, path),
    FOREIGN KEY (tenant_id, type_id)   REFERENCES zone_types (tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, parent_id) REFERENCES zones (tenant_id, id) ON DELETE RESTRICT
);

CREATE INDEX zones_path_gist ON zones USING gist (path);
CREATE INDEX zones_parent_idx ON zones (tenant_id, parent_id);

ALTER TABLE zone_types ENABLE ROW LEVEL SECURITY;
ALTER TABLE zone_types FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON zone_types TO fanalahidy_app
    USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant());

ALTER TABLE zones ENABLE ROW LEVEL SECURITY;
ALTER TABLE zones FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON zones TO fanalahidy_app
    USING (tenant_id = app_current_tenant()) WITH CHECK (tenant_id = app_current_tenant());

GRANT SELECT, INSERT, UPDATE, DELETE ON zone_types, zones TO fanalahidy_app;

-- +goose Down
DROP TABLE zones;
DROP TABLE zone_types;
