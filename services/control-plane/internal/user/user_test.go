package user

import "testing"

func TestNormalizeEmail(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"rasoa@bfv.mg", "rasoa@bfv.mg", true},
		{"  Rasoa@BFV.mg ", "rasoa@bfv.mg", true},
		{"rasoa.rakoto+banque@bfv.mg", "rasoa.rakoto+banque@bfv.mg", true},
		{"pas-un-email", "", false},
		{"rasoa@localhost", "", false},            // pas de domaine qualifié
		{"Rasoa <rasoa@bfv.mg>", "", false},       // forme « nom <adresse> » refusée
		{"rasoa@bfv.mg, admin@bfv.mg", "", false}, // liste d'adresses
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeEmail(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("normalizeEmail(%q) = %q, %v ; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestStatuses(t *testing.T) {
	for _, s := range []string{StatusActive, StatusSuspended, StatusFrozen, StatusLeft} {
		if !validStatus[s] {
			t.Errorf("%s should be valid", s)
		}
	}
	if validStatus["admin"] || validStatus[""] {
		t.Error("unknown statuses must be rejected")
	}
}
