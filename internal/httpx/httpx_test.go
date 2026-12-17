package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeJSON(t *testing.T) {
	type in struct {
		Name string `json:"name"`
	}
	cases := []struct {
		name, body string
		status     int
	}{
		{"valide", `{"name":"a"}`, 0},
		{"champ inconnu", `{"name":"a","role":"admin"}`, 400},
		{"syntaxe", `{"name":`, 400},
		{"deux objets", `{"name":"a"}{"name":"b"}`, 400},
		{"vide", ``, 400},
		{"trop gros", `{"name":"` + strings.Repeat("a", MaxBodyBytes) + `"}`, 413},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			var v in
			err := DecodeJSON(httptest.NewRecorder(), r, &v)
			if tc.status == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var p *Problem
			if !errors.As(err, &p) || p.Status != tc.status {
				t.Fatalf("got %v, want status %d", err, tc.status)
			}
		})
	}
}

func TestWriteErrorHidesInternalErrors(t *testing.T) {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil).WithContext(WithRequestID(t.Context(), "req-1"))
	WriteError(rec, r, errors.New(`pq: relation "secret_table" does not exist`))
	if rec.Code != 500 {
		t.Fatalf("status %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret_table") {
		t.Fatal("internal error leaked to the client")
	}
	var p Problem
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Instance != "req-1" || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("bad problem: %+v", p)
	}
}

func TestRequestIDIgnoresClientValue(t *testing.T) {
	var seen string
	h := RequestIDMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = RequestID(r.Context()) }))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Request-Id", "attacker-chosen")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if seen == "" || seen == "attacker-chosen" || rec.Header().Get("X-Request-Id") != seen {
		t.Fatalf("request id = %q", seen)
	}
}

func TestRecoverMiddleware(t *testing.T) {
	h := RecoverMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}
