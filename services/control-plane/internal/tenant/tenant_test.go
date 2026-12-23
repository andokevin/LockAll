package tenant

import (
	"errors"
	"testing"

	"github.com/andokevin/lockall/internal/httpx"
)

func TestCreateInputValidate(t *testing.T) {
	cases := []struct {
		name  string
		in    CreateInput
		field string // champ en erreur attendu ; vide = entrée valide
	}{
		{"valide", CreateInput{Slug: "bfv", Name: "Banque BFV"}, ""},
		{"slug avec majuscules", CreateInput{Slug: "BFV", Name: "x"}, "slug"},
		{"slug trop court", CreateInput{Slug: "ab", Name: "x"}, "slug"},
		{"slug avec espace", CreateInput{Slug: "acme corp", Name: "x"}, "slug"},
		{"slug terminé par un tiret", CreateInput{Slug: "acme-", Name: "x"}, "slug"},
		{"nom vide", CreateInput{Slug: "acme", Name: "   "}, "name"},
		{"gabarit inconnu", CreateInput{Slug: "acme", Name: "x", Template: "hopital"}, "template"},
		{"logo en http", CreateInput{Slug: "acme", Name: "x", Branding: &Branding{LogoURL: "http://x.mg/logo.png"}}, "branding.logo_url"},
		{"logo javascript:", CreateInput{Slug: "acme", Name: "x", Branding: &Branding{LogoURL: "javascript:alert(1)"}}, "branding.logo_url"},
		{"couleur invalide", CreateInput{Slug: "acme", Name: "x", Branding: &Branding{PrimaryColor: "red;}body{x"}}, "branding.primary_color"},
		{"profondeur 0", CreateInput{Slug: "acme", Name: "x", Settings: &Settings{MaxZoneDepth: 0, PasswordMinLength: 12}}, "settings.max_zone_depth"},
		{"mot de passe trop court", CreateInput{Slug: "acme", Name: "x", Settings: &Settings{MaxZoneDepth: 3, PasswordMinLength: 8}}, "settings.password_min_length"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Validate()
			if tc.field == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var p *httpx.Problem
			if !errors.As(err, &p) || p.Status != 422 {
				t.Fatalf("got %v, want a 422 Problem", err)
			}
			if _, ok := p.Errors[tc.field]; !ok {
				t.Fatalf("errors = %v, want field %q", p.Errors, tc.field)
			}
		})
	}
}

func TestDefaultsAreApplied(t *testing.T) {
	in := CreateInput{Slug: "acme", Name: "Acme"}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if in.Settings == nil || *in.Settings != DefaultSettings() || in.Branding == nil {
		t.Fatalf("defaults not applied: %+v", in)
	}
	if !in.Settings.MFARequired {
		t.Fatal("MFA must be required by default")
	}
}

func TestTemplatesListParentsFirst(t *testing.T) {
	for name, specs := range Templates {
		seen := map[string]bool{}
		for _, s := range specs {
			if s.Parent != "" && !seen[s.Parent] {
				t.Errorf("template %s: %q listed before its parent %q", name, s.Key, s.Parent)
			}
			seen[s.Key] = true
		}
	}
}
