package config

import (
	"testing"
	"time"
)

func TestLoader(t *testing.T) {
	t.Setenv("X_STR", "v")
	t.Setenv("X_INT", "42")
	t.Setenv("X_BAD_INT", "abc")
	t.Setenv("X_DUR", "3s")
	t.Setenv("X_BOOL", "true")

	var l Loader
	if l.String("X_STR", "d") != "v" || l.String("X_MISSING", "d") != "d" {
		t.Fatal("String")
	}
	if l.Int("X_INT", 0) != 42 || l.Duration("X_DUR", 0) != 3*time.Second || !l.Bool("X_BOOL", false) {
		t.Fatal("typed getters")
	}
	if l.Err() != nil {
		t.Fatalf("unexpected error: %v", l.Err())
	}
	l.Int("X_BAD_INT", 1)
	l.Required("X_REQUIRED_MISSING")
	l.Check(false, "custom")
	if err := l.Err(); err == nil {
		t.Fatal("expected aggregated errors")
	}
}
