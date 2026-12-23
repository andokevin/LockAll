package api_test

// Tests M2 : synchronisation vers l'IdP par l'outbox (#36, #38).

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/andokevin/lockall/internal/idp"
	"github.com/andokevin/lockall/services/control-plane/internal/idpsync"
)

// drain traite l'outbox jusqu'à ce qu'il n'y ait plus rien d'exécutable.
func drain(t *testing.T, w *idpsync.Worker) {
	t.Helper()
	for i := 0; i < 50; i++ {
		n, err := w.ProcessBatch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	t.Fatal("outbox never drained")
}

func (c *client) admin(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), c.db.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

func TestIdPSyncWorker(t *testing.T) {
	c := newClient(t)
	fake := idp.NewFake()
	w := &idpsync.Worker{Pool: c.db.App, Adapter: fake, RedirectURIs: []string{"http://localhost:8085/callback"}}
	admin := c.admin(t)
	ctx := context.Background()

	wd := c.seed("bfv")
	drain(t, w)

	if _, ok := fake.Tenant("bfv"); !ok {
		t.Fatal("tenant not provisioned in the IdP")
	}
	tn := c.must(200, "GET", "/admin/tenants/bfv", "", nil)
	if st := tn["idp"].(map[string]any); st["status"] != "ready" || st["client_id"] != "fanalahidy-bfv" {
		t.Fatalf("tenant idp state = %v", st)
	}
	manager := uuid.MustParse(wd.Manager)
	u, ok := fake.User(manager)
	if !ok || !u.Active || u.Username() != "bfv.rasoa@bfv.mg" || len(u.Claims.Zones) != 0 {
		t.Fatalf("user projection = %+v", u)
	}

	t.Run("affectation → zone claims", func(t *testing.T) {
		c.must(201, "POST", "/v1/role-assignments", "bfv", map[string]any{
			"user_id": wd.Manager, "role_id": wd.RoleManager, "zone_id": wd.Analamanga, "reason": "Directrice régionale"})
		drain(t, w)
		u, _ := fake.User(manager)
		if len(u.Claims.Zones) != 1 || u.Claims.Zones[0].ZoneID.String() != wd.Analamanga ||
			u.Claims.Zones[0].Roles[0] != "manager" || !u.Claims.Zones[0].Inherit {
			t.Fatalf("zone claims = %+v", u.Claims.Zones)
		}
		if u.Claims.TenantSlug != "bfv" || u.Claims.UserID != manager || u.Claims.RightsVersion < 2 {
			t.Fatalf("claims = %+v", u.Claims)
		}
	})

	t.Run("déplacement de zone → chemins mis à jour", func(t *testing.T) {
		before, _ := fake.User(manager)
		pays2 := c.must(201, "POST", "/v1/zones", "bfv", map[string]any{"type_id": typeOf(c, wd, wd.Country), "name": "Comores"})
		c.must(200, "POST", "/v1/zones/"+wd.Analamanga+"/move", "bfv", map[string]any{"parent_id": id(pays2)})
		drain(t, w)
		after, _ := fake.User(manager)
		if after.Claims.Zones[0].Path == before.Claims.Zones[0].Path || after.Claims.RightsVersion <= before.Claims.RightsVersion {
			t.Fatalf("claims not refreshed after move: %+v → %+v", before.Claims, after.Claims)
		}
	})

	t.Run("expiration d'un droit temporaire", func(t *testing.T) {
		c.must(201, "POST", "/v1/role-assignments", "bfv", map[string]any{
			"user_id": wd.Seller, "role_id": wd.RoleSeller, "zone_id": wd.Toamasina, "reason": "Intérim",
			"valid_to": time.Now().Add(2 * time.Second)})
		drain(t, w)
		seller := uuid.MustParse(wd.Seller)
		u, _ := fake.User(seller)
		if len(u.Claims.Zones) != 1 {
			t.Fatalf("temporary right not projected: %+v", u.Claims.Zones)
		}
		zv := u.Claims.RightsVersion
		time.Sleep(3500 * time.Millisecond)
		drain(t, w)
		u, _ = fake.User(seller)
		if len(u.Claims.Zones) != 0 || u.Claims.RightsVersion <= zv {
			t.Fatalf("expired right still projected or zv not bumped: %+v", u.Claims)
		}
	})

	t.Run("suspension → compte désactivé et sessions révoquées", func(t *testing.T) {
		c.must(200, "PATCH", "/v1/users/"+wd.Seller, "bfv", map[string]any{"status": "suspended"})
		drain(t, w)
		seller := uuid.MustParse(wd.Seller)
		u, _ := fake.User(seller)
		if u.Active || fake.Revoked[seller] == 0 {
			t.Fatalf("suspended user still active in IdP: %+v", u)
		}
	})

	t.Run("panne de l'IdP → retry avec backoff", func(t *testing.T) {
		fake.FailNext = errors.New("idp down")
		c.must(200, "PATCH", "/v1/users/"+wd.Manager, "bfv", map[string]any{"display_name": "Rasoa R."})
		if _, err := w.ProcessBatch(ctx); err != nil {
			t.Fatal(err)
		}
		var attempts int
		var lastErr *string
		if err := admin.QueryRow(ctx, `SELECT attempts, last_error FROM idp_outbox WHERE processed_at IS NULL AND kind = 'user.sync' ORDER BY id DESC LIMIT 1`).
			Scan(&attempts, &lastErr); err != nil {
			t.Fatal(err)
		}
		if attempts != 1 || lastErr == nil || *lastErr != "idp down" {
			t.Fatalf("attempts=%d last_error=%v", attempts, lastErr)
		}
		// Le backoff a reporté l'événement : on l'avance pour le test.
		if _, err := admin.Exec(ctx, `UPDATE idp_outbox SET not_before = now() WHERE processed_at IS NULL`); err != nil {
			t.Fatal(err)
		}
		drain(t, w)
		if u, _ := fake.User(manager); u.DisplayName != "Rasoa R." {
			t.Fatalf("retry did not apply the change: %+v", u)
		}
	})

	t.Run("utilisateur synchronisé seulement quand le tenant est prêt", func(t *testing.T) {
		c.must(201, "POST", "/admin/tenants", "", map[string]any{"slug": "boa", "name": "BOA"})
		if _, err := admin.Exec(ctx, `UPDATE idp_outbox SET not_before = now() + interval '1 hour' WHERE kind = 'tenant.provision' AND processed_at IS NULL`); err != nil {
			t.Fatal(err)
		}
		u := c.must(201, "POST", "/v1/users", "boa", map[string]any{"email": "a@boa.mg", "display_name": "A"})
		drain(t, w)
		if _, ok := fake.User(uuid.MustParse(id(u))); ok {
			t.Fatal("user projected before its tenant was provisioned")
		}
		if _, err := admin.Exec(ctx, `UPDATE idp_outbox SET not_before = now() WHERE processed_at IS NULL`); err != nil {
			t.Fatal(err)
		}
		drain(t, w)
		time.Sleep(2100 * time.Millisecond) // l'utilisateur a été reporté de 2 s
		drain(t, w)
		if _, ok := fake.User(uuid.MustParse(id(u))); !ok {
			t.Fatal("user not projected once the tenant is ready")
		}
	})
}
