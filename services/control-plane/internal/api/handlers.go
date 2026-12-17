package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/andokevin/lockall/internal/httpx"
	"github.com/andokevin/lockall/services/control-plane/internal/role"
	"github.com/andokevin/lockall/services/control-plane/internal/tenant"
	"github.com/andokevin/lockall/services/control-plane/internal/user"
	"github.com/andokevin/lockall/services/control-plane/internal/zone"
)

// ---------- tenants (super-admin) ----------

func (s *Server) listTenants(w http.ResponseWriter, r *http.Request) {
	after, limit, err := pageParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := s.Tenants.List(r.Context(), after, limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, makePage(items, limit, func(t tenant.Tenant) uuid.UUID { return t.ID }))
}

func (s *Server) createTenant(w http.ResponseWriter, r *http.Request) {
	var in tenant.CreateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := s.Tenants.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, t)
}

func (s *Server) getTenant(w http.ResponseWriter, r *http.Request) {
	t, err := s.Tenants.GetBySlug(r.Context(), chi.URLParam(r, "slug"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (s *Server) updateTenant(w http.ResponseWriter, r *http.Request) {
	var in tenant.UpdateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := s.Tenants.Update(r.Context(), chi.URLParam(r, "slug"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

// ---------- zones ----------

func (s *Server) zoneRoutes(r chi.Router) {
	r.Get("/zone-types", s.listZoneTypes)
	r.Post("/zone-types", s.createZoneType)
	r.Patch("/zone-types/{id}", s.updateZoneType)
	r.Delete("/zone-types/{id}", s.deleteZoneType)

	r.Get("/zones", s.listZones)
	r.Post("/zones", s.createZone)
	r.Get("/zones/{id}", s.getZone)
	r.Patch("/zones/{id}", s.renameZone)
	r.Post("/zones/{id}/move", s.moveZone)
	r.Post("/zones/{id}/archive", s.archiveZone)
	r.Get("/zones/{id}/descendants", s.zoneDescendants)
	r.Get("/zones/{id}/ancestors", s.zoneAncestors)
}

func (s *Server) listZoneTypes(w http.ResponseWriter, r *http.Request) {
	items, err := s.Zones.ListTypes(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Page[zone.Type]{Items: items})
}

func (s *Server) createZoneType(w http.ResponseWriter, r *http.Request) {
	var in zone.CreateTypeInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := s.Zones.CreateType(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, t)
}

func (s *Server) updateZoneType(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "zone type")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Label string `json:"label"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := s.Zones.UpdateTypeLabel(r.Context(), id, in.Label)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (s *Server) deleteZoneType(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "zone type")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.Zones.DeleteType(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listZones(w http.ResponseWriter, r *http.Request) {
	after, limit, err := pageParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var parent *uuid.UUID
	if v := r.URL.Query().Get("parent_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.WriteError(w, r, httpx.BadRequest("invalid parent_id"))
			return
		}
		parent = &id
	}
	items, err := s.Zones.List(r.Context(), parent, after, limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, makePage(items, limit, func(z zone.Zone) uuid.UUID { return z.ID }))
}

func (s *Server) createZone(w http.ResponseWriter, r *http.Request) {
	var in zone.CreateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	z, err := s.Zones.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, z)
}

func (s *Server) getZone(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "zone")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	z, err := s.Zones.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, z)
}

func (s *Server) renameZone(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "zone")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	z, err := s.Zones.Rename(r.Context(), id, in.Name)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, z)
}

func (s *Server) moveZone(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "zone")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in struct {
		ParentID uuid.UUID `json:"parent_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	z, err := s.Zones.Move(r.Context(), id, in.ParentID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, z)
}

func (s *Server) archiveZone(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "zone")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	z, err := s.Zones.Archive(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, z)
}

func (s *Server) zoneDescendants(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "zone")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := s.Zones.Descendants(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Page[zone.Zone]{Items: items})
}

func (s *Server) zoneAncestors(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "zone")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := s.Zones.Ancestors(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Page[zone.Zone]{Items: items})
}

// ---------- utilisateurs ----------

func (s *Server) userRoutes(r chi.Router) {
	r.Get("/users", s.listUsers)
	r.Post("/users", s.createUser)
	r.Get("/users/{id}", s.getUser)
	r.Patch("/users/{id}", s.updateUser)
	r.Get("/users/{id}/zones", s.listMemberships)
	r.Post("/users/{id}/zones", s.addMembership)
	r.Get("/users/{id}/role-assignments", s.listUserAssignments)
	r.Get("/users/{id}/effective-roles", s.effectiveRoles)
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	after, limit, err := pageParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := s.Users.List(r.Context(), after, limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, makePage(items, limit, func(u user.User) uuid.UUID { return u.ID }))
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var in user.CreateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := s.Users.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, u)
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "user")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := s.Users.Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "user")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in user.UpdateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := s.Users.Update(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, u)
}

func (s *Server) listMemberships(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "user")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := s.Users.ActiveMemberships(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Page[user.Membership]{Items: items})
}

func (s *Server) addMembership(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "user")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in user.MembershipInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m, err := s.Users.AddMembership(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

// ---------- rôles ----------

func (s *Server) roleRoutes(r chi.Router) {
	r.Get("/roles", s.listRoles)
	r.Post("/roles", s.createRole)
	r.Post("/role-assignments", s.assignRole)
	r.Post("/role-assignments/{id}/end", s.endAssignment)
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	items, err := s.Roles.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Page[role.Role]{Items: items})
}

func (s *Server) createRole(w http.ResponseWriter, r *http.Request) {
	var in role.CreateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ro, err := s.Roles.Create(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, ro)
}

func (s *Server) assignRole(w http.ResponseWriter, r *http.Request) {
	var in role.AssignInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, err := s.Roles.Assign(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, a)
}

func (s *Server) endAssignment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "role assignment")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a, err := s.Roles.End(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

func (s *Server) listUserAssignments(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "user")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := s.Users.Get(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := s.Roles.ListForUser(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Page[role.Assignment]{Items: items})
}

func (s *Server) effectiveRoles(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id", "user")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	zoneID, err := uuid.Parse(r.URL.Query().Get("zone_id"))
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("zone_id query parameter is required"))
		return
	}
	if _, err := s.Users.Get(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := s.Roles.EffectiveRoles(r.Context(), id, zoneID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Page[role.EffectiveRole]{Items: items})
}
