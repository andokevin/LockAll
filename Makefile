# Fanalahidy — tâches courantes. `make help` liste les cibles.
COMPOSE := docker compose -f deploy/compose/compose.yaml --env-file deploy/compose/.env
ENV_FILE := deploy/compose/.env

.DEFAULT_GOAL := help
.PHONY: help env authentik-logs up down reset logs ps psql build test test-unit test-cover lint fmt vet migrate-up migrate-down demo-m1 demo-m2 test-authentik openapi-lint

help: ## Affiche cette aide
	@grep -E '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

env: ## Crée deploy/compose/.env avec des secrets aléatoires (si absent)
	@test -f $(ENV_FILE) && echo "$(ENV_FILE) existe déjà" || ( \
	  echo "POSTGRES_PASSWORD=$$(openssl rand -hex 16)"; \
	  echo "FANALAHIDY_MIGRATOR_PASSWORD=$$(openssl rand -hex 16)"; \
	  echo "FANALAHIDY_APP_PASSWORD=$$(openssl rand -hex 16)"; \
	  echo "CP_DEV_ADMIN_TOKEN=$$(openssl rand -hex 32)"; \
	  echo "AUTHENTIK_DB_PASSWORD=$$(openssl rand -hex 16)"; \
	  echo "AUTHENTIK_SECRET_KEY=$$(openssl rand -hex 40)"; \
	  echo "AUTHENTIK_BOOTSTRAP_PASSWORD=$$(openssl rand -hex 12)"; \
	  echo "AUTHENTIK_BOOTSTRAP_TOKEN=$$(openssl rand -hex 32)" ) > $(ENV_FILE) && echo "$(ENV_FILE) créé"

up: env ## Démarre la stack (PostgreSQL, Authentik, control plane)
	$(COMPOSE) up -d --build --wait

down: ## Arrête la stack (les données sont conservées)
	$(COMPOSE) down

reset: ## Arrête la stack et supprime les données
	$(COMPOSE) down -v

authentik-logs: ## Suit les logs d'Authentik
	$(COMPOSE) logs -f authentik-server authentik-worker

logs: ## Suit les logs
	$(COMPOSE) logs -f

ps: ## État des services
	$(COMPOSE) ps

psql: ## Shell psql (superuser) sur la base fanalahidy
	$(COMPOSE) exec postgres psql -U postgres -d fanalahidy

build: ## Compile tous les binaires Go
	go build ./...

test: ## Tous les tests (PostgreSQL via TEST_DATABASE_URL ou testcontainers/Docker)
	go test -race -count=1 ./...

test-unit: ## Tests sans base de données
	go test -race -count=1 ./internal/config/... ./internal/httpx/...

test-cover: ## Tests avec couverture (coverage.html)
	go test -race -count=1 -coverpkg=./... -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

lint: ## golangci-lint
	golangci-lint run ./...

vet: ## go vet
	go vet ./...

fmt: ## Formate le code
	gofmt -w -s .

migrate-up: env ## Applique les migrations
	$(COMPOSE) run --rm control-plane migrate up

migrate-down: env ## Annule la dernière migration
	$(COMPOSE) run --rm control-plane migrate down

demo-m1: ## Démo du milestone M1 (stack démarrée)
	./scripts/demo-m1.sh

demo-m2: ## Démo du milestone M2 : Authentik, OIDC, Zone Claims (stack démarrée)
	./scripts/demo-m2.sh

test-authentik: ## Test d'intégration de l'adaptateur contre l'Authentik du Compose
	AUTHENTIK_TEST_URL=http://authentik.localhost:9000 AUTHENTIK_TEST_TOKEN=$$(grep '^AUTHENTIK_BOOTSTRAP_TOKEN=' $(ENV_FILE) | cut -d= -f2) \
	  go test -count=1 -v ./internal/idp/authentik/

openapi-lint: ## Valide api/openapi.yaml
	npx --yes @redocly/cli@latest lint api/openapi.yaml
