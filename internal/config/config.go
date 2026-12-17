// Package config charge la configuration depuis l'environnement et la valide
// au démarrage : un service mal configuré doit refuser de démarrer.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Loader accumule les erreurs de configuration pour toutes les afficher d'un coup.
type Loader struct {
	errs []error
}

// String lit une variable ; def est utilisé si elle est absente.
func (l *Loader) String(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// Required lit une variable obligatoire.
func (l *Loader) Required(key string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		l.errs = append(l.errs, fmt.Errorf("%s is required", key))
	}
	return v
}

// Int lit un entier.
func (l *Loader) Int(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s must be an integer", key))
		return def
	}
	return n
}

// Duration lit une durée Go (ex. "15s").
func (l *Loader) Duration(key string, def time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s must be a duration (e.g. 15s)", key))
		return def
	}
	return d
}

// Bool lit un booléen.
func (l *Loader) Bool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		l.errs = append(l.errs, fmt.Errorf("%s must be a boolean", key))
		return def
	}
	return b
}

// Check ajoute une erreur si cond est faux.
func (l *Loader) Check(cond bool, msg string) {
	if !cond {
		l.errs = append(l.errs, errors.New(msg))
	}
}

// Err renvoie toutes les erreurs rencontrées.
func (l *Loader) Err() error { return errors.Join(l.errs...) }
