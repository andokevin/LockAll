// Package outbox écrit les événements de synchronisation IdP dans la même
// transaction que le changement métier (pattern « transactional outbox ») :
// si la transaction échoue, rien n'est publié ; si elle réussit, l'événement
// sera traité, même après un redémarrage.
package outbox

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Types d'événements.
const (
	KindTenantProvision = "tenant.provision"
	KindUserSync        = "user.sync"
	// KindUserExpire est planifié à l'échéance d'un droit : le worker incrémente
	// alors la version des droits puis resynchronise les claims.
	KindUserExpire = "user.expire"
)

// Enqueue ajoute un événement. notBefore permet de planifier un traitement
// futur (ex. expiration d'une affectation) ; nil = dès que possible.
func Enqueue(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, kind string, aggregateID uuid.UUID, notBefore *time.Time) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO idp_outbox (tenant_id, kind, aggregate_id, not_before) VALUES ($1, $2, $3, COALESCE($4, now()))`,
		tenantID, kind, aggregateID, notBefore)
	return err
}

// BumpRights incrémente la version des droits d'utilisateurs et planifie leur
// synchronisation (leurs Zone Claims ont changé).
func BumpRights(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, userIDs []uuid.UUID, notBefore *time.Time) error {
	if len(userIDs) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET rights_version = rights_version + 1 WHERE id = ANY($1)`, userIDs); err != nil {
		return err
	}
	for _, id := range userIDs {
		if err := Enqueue(ctx, tx, tenantID, KindUserSync, id, notBefore); err != nil {
			return err
		}
	}
	return nil
}
