// Package api expose l'API REST du control plane (contrat : api/openapi.yaml).
package api

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andokevin/lockall/internal/authn"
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
	// DevToken identifie l'opérateur de la plateforme (routes d'administration).
	// Ce n'est PAS un mécanisme de production : il sera remplacé par un compte
	// opérateur OIDC soumis au step-up (M7).
	DevToken string
	// Verifier valide les access tokens OIDC des utilisateurs des tenants.
	Verifier *authn.Verifier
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
		Verifier: authn.NewVerifier(),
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

	r.Route("/admin/tenants", func(r chi.Router) {
		r.Use(s.requireDevToken)
		r.Get("/", s.listTenants)
		r.Post("/", s.createTenant)
		r.Get("/{slug}", s.getTenant)
		r.Patch("/{slug}", s.updateTenant)
	})

	r.Route("/v1", func(r chi.Router) {
		// Opérateur (jeton de dev) ou utilisateur du tenant (access token OIDC).
		r.Use(s.authenticate)
		r.Get("/me", s.me)
		// Administration du tenant : réservée à l'opérateur tant que l'autorisation
		// fine (Cedar, M3) n'existe pas — sinon tout utilisateur pourrait se donner des rôles.
		r.Group(func(r chi.Router) {
			r.Use(requireOperator)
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

func (s *Server) isDevToken(tok string) bool {
	return s.DevToken != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(s.DevToken)) == 1
}

func unauthorized(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="fanalahidy"`)
	httpx.WriteError(w, r, httpx.Unauthorized())
}

// requireDevToken exige le jeton de l'opérateur, comparé en temps constant.
func (s *Server) requireDevToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, ok := authn.BearerToken(r.Header.Get("Authorization"))
		if !ok || !s.isDevToken(tok) {
			unauthorized(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireOperator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := authn.From(r.Context()); !ok || p.Kind != authn.KindOperator {
			httpx.WriteError(w, r, httpx.Forbidden())
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authenticate identifie l'appelant d'une route /v1 et fixe le tenant :
//   - jeton opérateur : le tenant vient de l'en-tête X-Tenant ;
//   - access token OIDC : le jeton doit avoir été émis par l'IdP de ce tenant
//     (iss, aud) et porter son identifiant (tid) — un en-tête X-Tenant falsifié
//     ne permet donc pas de changer de tenant. L'utilisateur doit être actif.
//
// Pour un appelant non opérateur, tout échec répond 401 sans préciser si le
// tenant existe (pas d'énumération).
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, ok := authn.BearerToken(r.Header.Get("Authorization"))
		if !ok {
			unauthorized(w, r)
			return
		}
		operator := s.isDevToken(tok)
		slug := r.Header.Get(TenantHeader)
		if !tenant.ValidSlug(slug) {
			if operator {
				httpx.WriteError(w, r, httpx.BadRequest("missing or invalid "+TenantHeader+" header"))
			} else {
				unauthorized(w, r)
			}
			return
		}
		t, err := s.Tenants.GetBySlug(r.Context(), slug)
		if err != nil || t.Status != tenant.StatusActive {
			switch {
			case !operator:
				unauthorized(w, r)
			case err != nil:
				httpx.WriteError(w, r, err)
			default:
				httpx.WriteError(w, r, httpx.Forbidden())
			}
			return
		}
		ctx := db.WithTenant(r.Context(), t.ID)
		if operator {
			p := &authn.Principal{Kind: authn.KindOperator, TenantID: t.ID, TenantSlug: t.Slug}
			next.ServeHTTP(w, r.WithContext(authn.WithPrincipal(ctx, p)))
			return
		}
		if t.IDP.Status != "ready" || t.IDP.Issuer == nil || t.IDP.ClientID == nil {
			unauthorized(w, r)
			return
		}
		p, err := s.Verifier.Verify(ctx, tok, authn.Expectation{
			Issuer: *t.IDP.Issuer, Audience: *t.IDP.ClientID, TenantID: t.ID, TenantSlug: t.Slug,
		})
		if err != nil {
			slog.InfoContext(ctx, "token rejected", "request_id", httpx.RequestID(ctx), "tenant", t.Slug, "reason", err.Error())
			unauthorized(w, r)
			return
		}
		u, err := s.Users.Get(ctx, p.UserID)
		if err != nil || u.Status != "active" {
			slog.InfoContext(ctx, "token rejected", "request_id", httpx.RequestID(ctx), "tenant", t.Slug, "reason", "user unknown or not active")
			unauthorized(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(authn.WithPrincipal(ctx, p)))
	})
}

// me renvoie l'identité de l'appelant et indique si les droits portés par le
// jeton sont à jour (zv du jeton = version courante des droits).
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	p, _ := authn.From(r.Context())
	out := map[string]any{"principal": p}
	if p.Kind == authn.KindUser {
		u, err := s.Users.Get(r.Context(), p.UserID)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		out["user"] = u
		out["rights_version"] = u.RightsVersion
		out["claims_fresh"] = p.RightsVersion == u.RightsVersion
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// TenantHeader porte le slug du tenant. Pour un utilisateur, il est vérifié
// contre le claim tid de son jeton : il ne peut pas servir à changer de tenant.
const TenantHeader = "X-Tenant"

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
