#!/bin/sh
# Exécuté une seule fois, à la création du volume PostgreSQL.
# - fanalahidy_migrator : propriétaire du schéma, applique les migrations ;
# - fanalahidy_app      : rôle de l'application, NOSUPERUSER NOBYPASSRLS, soumis à la RLS.
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres \
  -v migrator_pw="$FANALAHIDY_MIGRATOR_PASSWORD" -v app_pw="$FANALAHIDY_APP_PASSWORD" <<'SQL'
CREATE ROLE fanalahidy_migrator LOGIN PASSWORD :'migrator_pw';
CREATE ROLE fanalahidy_app LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE PASSWORD :'app_pw';
CREATE DATABASE fanalahidy OWNER fanalahidy_migrator;
REVOKE ALL ON DATABASE fanalahidy FROM PUBLIC;
GRANT CONNECT ON DATABASE fanalahidy TO fanalahidy_app;
SQL
