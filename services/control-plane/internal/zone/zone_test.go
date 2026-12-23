package zone

import (
	"regexp"
	"testing"

	"github.com/google/uuid"
)

// Un label ltree n'accepte que lettres, chiffres et « _ » (et « - » depuis PostgreSQL 16).
var ltreeLabel = regexp.MustCompile(`^[A-Za-z0-9_]{1,1000}$`)

func TestLabelIsAValidStableLtreeLabel(t *testing.T) {
	id := uuid.MustParse("ba3b9759-d20c-483e-a864-6149d78af77b")
	got := label(id)
	if got != "zba3b9759d20c483ea8646149d78af77b" {
		t.Fatalf("label = %q", got)
	}
	if !ltreeLabel.MatchString(got) {
		t.Fatalf("%q is not a valid ltree label", got)
	}
	if label(id) != got {
		t.Fatal("label must be deterministic")
	}
}

func TestLabelsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 10_000; i++ {
		l := label(uuid.New())
		if seen[l] {
			t.Fatalf("duplicate label %s", l)
		}
		seen[l] = true
	}
}

func TestKeyRegex(t *testing.T) {
	for key, ok := range map[string]bool{
		"agence": true, "sous_region": true, "r2": true,
		"Agence": false, "2agence": false, "agence-1": false, "": false, "a b": false,
	} {
		if keyRe.MatchString(key) != ok {
			t.Errorf("key %q: got %v, want %v", key, !ok, ok)
		}
	}
}
