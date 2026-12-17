// Package migrations embarque les migrations SQL (goose) dans le binaire.
package migrations

import "embed"

// FS contient les fichiers *.sql de migration.
//
//go:embed *.sql
var FS embed.FS
