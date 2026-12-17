// Package api expose l'API REST du control plane (contrat : api/openapi.yaml).
package api

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andokevin/lockall/internal/db"
	"github.com/andokevin/lockall/internal/httpx"
	"github.com/andokevin/lockall/services/control-plane/internal/role"
	"github.com/andokevin/lockall/services/control-plane/internal/tenant"
	"github.com/andokevin/lockall/services/control-plane/internal/user"
	"github.com/andokevin/lockall/services/control-plane/internal/zone"
)

// Server regroupe les dépendances des handlers.
type Server struct {
	Pool    *pgxpool.Pool
	Tenants *tenant.Store
	Zones   *zone.Store
	Users   *user.Store
	Roles   *role.Store
	// DevToken protège toute l'API tant que l'authentification OIDC (M2) n'existe
	// pas. Ce n'est PAS un mécanisme de production.
	DevToken string
}

// New construit un serveur à partir d'un pool PostgreSQL (rôle applicatif).
func New(pool *pgxpool.Pool, devToken string) *Server {
	return &Server{
		Pool:     pool,
		Tenants:  &tenant.Store{Pool: pool},
		Zones:    &zone.Store{Pool: pool},
		Users:    &user.Store{Pool: pool},
		Roles:    &role.Store{Pool: pool},
		DevToken: devToken,
	}
}

// Routes renvoie le routeur HTTP complet.
func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(httpx.RequestIDMiddleware, httpx.RecoverMiddleware, httpx.LogMiddleware, httpx.SecurityHeaders)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", s.readyz)

	r.Group(func(r chi.Router) {
		r.Use(s.requireDevToken)

		r.Route("/admin/tenants", func(r chi.Router) {
			r.Get("/", s.listTenants)
			r.Post("/", s.createTenant)
			r.Get("/{slug}", s.getTenant)
			r.Patch("/{slug}", s.updateTenant)
		})

		r.Route("/v1", func(r chi.Router) {
			r.Use(s.resolveTenant)
			s.zoneRoutes(r)
			s.userRoutes(r)
			s.roleRoutes(r)
		})
	})

	r.NotFound(func(w http.ResponseWriter, r *http.Request) { httpx.WriteError(w, r, httpx.NotFound("route")) })
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, &httpx.Problem{Type: "about:blank", Title: "Method Not Allowed", Status: http.StatusMethodNotAllowed})
	})
	return r
}

func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Pool.Ping(ctx); err != nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// requireDevToken exige "Authorization: Bearer <token de dev>", comparé en
// temps constant. Remplacé par la validation OIDC en M2 (#40).
func (s *Server) requireDevToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || s.DevToken == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.DevToken)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="fanalahidy"`)
			httpx.WriteError(w, r, httpx.Unauthorized())
			return
		}
		next.ServeHTTP(w, r)
	})
}

// TenantHeader porte le slug du tenant en développement. En M2, le tenant
// viendra du sous-domaine et sera vérifié contre le claim tid du jeton.
const TenantHeader = "X-Tenant"

// resolveTenant place le tenant courant dans le contexte. Toutes les données
// lues ensuite passent par db.WithTenantTx, donc par la RLS.
func (s *Server) resolveTenant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug := r.Header.Get(TenantHeader)
		if !tenant.ValidSlug(slug) {
			httpx.WriteError(w, r, httpx.BadRequest("missing or invalid "+TenantHeader+" header"))
			return
		}
		t, err := s.Tenants.GetBySlug(r.Context(), slug)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if t.Status != tenant.StatusActive {
			httpx.WriteError(w, r, httpx.Forbidden())
			return
		}
		next.ServeHTTP(w, r.WithContext(db.WithTenant(r.Context(), t.ID)))
	})
}

// ---------- helpers ----------

// Page est la forme des réponses paginées.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func pageParams(r *http.Request) (uuid.UUID, int, error) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			return uuid.Nil, 0, httpx.BadRequest("limit must be between 1 and 200")
		}
		limit = n
	}
	after := uuid.Nil
	if v := r.URL.Query().Get("cursor"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return uuid.Nil, 0, httpx.BadRequest("invalid cursor")
		}
		after = id
	}
	return after, limit, nil
}

func makePage[T any](items []T, limit int, id func(T) uuid.UUID) Page[T] {
	p := Page[T]{Items: items}
	if len(items) == limit {
		c := id(items[len(items)-1]).String()
		p.NextCursor = &c
	}
	return p
}

// pathID lit un identifiant d'URL. Un identifiant invalide répond 404, comme un
// identifiant inconnu : on ne distingue pas les deux cas.
func pathID(r *http.Request, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, httpx.NotFound(what)
	}
	return id, nil
}
