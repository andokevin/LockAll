package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"

	"github.com/andokevin/lockall/services/control-plane/internal/api"
)

// TestOpenAPIContract vérifie que chaque route du code est décrite dans
// api/openapi.yaml, et inversement (#28).
func TestOpenAPIContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	methods := map[string]bool{"get": true, "post": true, "put": true, "patch": true, "delete": true}
	inSpec := map[string]bool{}
	for p, ops := range spec.Paths {
		for m := range ops {
			if methods[m] {
				inSpec[strings.ToUpper(m)+" "+p] = true
			}
		}
	}

	param := regexp.MustCompile(`\{[^}]+\}`)
	norm := func(p string) string { return param.ReplaceAllString(strings.TrimSuffix(p, "/"), "{}") }
	specNorm := map[string]bool{}
	for k := range inSpec {
		specNorm[norm(k)] = true
	}

	inCode := map[string]bool{}
	router := api.New(nil, "x").Routes().(chi.Routes)
	err = chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		inCode[norm(method+" "+route)] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var missingInSpec, missingInCode []string
	for r := range inCode {
		if !specNorm[r] {
			missingInSpec = append(missingInSpec, r)
		}
	}
	for r := range specNorm {
		if !inCode[r] {
			missingInCode = append(missingInCode, r)
		}
	}
	sort.Strings(missingInSpec)
	sort.Strings(missingInCode)
	if len(missingInSpec) > 0 || len(missingInCode) > 0 {
		t.Fatalf("routes absentes du spec : %v\nroutes du spec non implémentées : %v", missingInSpec, missingInCode)
	}
}
