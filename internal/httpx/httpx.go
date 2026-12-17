// Package httpx regroupe les helpers HTTP partagés par les services Fanalahidy :
// réponses JSON, erreurs au format Problem Details (RFC 9457), décodage strict
// des corps de requête et middlewares transverses (request id, logs, recover).
package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"
)

// MaxBodyBytes limite la taille des corps JSON acceptés.
const MaxBodyBytes = 1 << 20 // 1 Mio

// Problem est une erreur au format RFC 9457 (application/problem+json).
type Problem struct {
	Type     string            `json:"type"`
	Title    string            `json:"title"`
	Status   int               `json:"status"`
	Detail   string            `json:"detail,omitempty"`
	Instance string            `json:"instance,omitempty"`
	Errors   map[string]string `json:"errors,omitempty"`
}

func (p *Problem) Error() string { return fmt.Sprintf("%d %s: %s", p.Status, p.Title, p.Detail) }

// Constructeurs d'erreurs courantes. Le détail ne doit jamais contenir
// d'information interne (SQL, stack trace) : il est renvoyé au client.
func BadRequest(detail string) *Problem {
	return &Problem{Type: "about:blank", Title: "Bad Request", Status: http.StatusBadRequest, Detail: detail}
}

func Validation(fields map[string]string) *Problem {
	return &Problem{Type: "https://fanalahidy.dev/problems/validation", Title: "Validation failed",
		Status: http.StatusUnprocessableEntity, Detail: "one or more fields are invalid", Errors: fields}
}

func NotFound(what string) *Problem {
	return &Problem{Type: "about:blank", Title: "Not Found", Status: http.StatusNotFound, Detail: what + " not found"}
}

func Conflict(detail string) *Problem {
	return &Problem{Type: "about:blank", Title: "Conflict", Status: http.StatusConflict, Detail: detail}
}

func Unauthorized() *Problem {
	return &Problem{Type: "about:blank", Title: "Unauthorized", Status: http.StatusUnauthorized}
}

func Forbidden() *Problem {
	return &Problem{Type: "about:blank", Title: "Forbidden", Status: http.StatusForbidden}
}

// WriteJSON écrit v en JSON avec le code HTTP donné.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError convertit err en Problem Details. Une erreur qui n'est pas un
// *Problem est journalisée et renvoyée comme 500 générique.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var p *Problem
	if !errors.As(err, &p) {
		slog.ErrorContext(r.Context(), "internal error", "err", err, "path", r.URL.Path)
		p = &Problem{Type: "about:blank", Title: "Internal Server Error", Status: http.StatusInternalServerError}
	}
	out := *p
	out.Instance = RequestID(r.Context())
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(out.Status)
	_ = json.NewEncoder(w).Encode(out)
}

// DecodeJSON lit un corps JSON strict : taille limitée, champs inconnus refusés
// (protection contre le mass assignment), un seul objet.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return &Problem{Type: "about:blank", Title: "Payload Too Large", Status: http.StatusRequestEntityTooLarge}
		}
		return BadRequest("invalid JSON body: " + sanitizeJSONError(err))
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return BadRequest("body must contain a single JSON object")
	}
	return nil
}

func sanitizeJSONError(err error) string {
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &se):
		return fmt.Sprintf("syntax error at offset %d", se.Offset)
	case errors.As(err, &te):
		return fmt.Sprintf("field %q has the wrong type", te.Field)
	case errors.Is(err, io.EOF):
		return "empty body"
	default:
		// json: unknown field "x" — message sûr et utile.
		return err.Error()
	}
}

type ctxKey int

const requestIDKey ctxKey = iota

// RequestID renvoie l'identifiant de requête porté par ctx.
func RequestID(ctx context.Context) string {
	v, _ := ctx.Value(requestIDKey).(string)
	return v
}

// WithRequestID attache un identifiant de requête à ctx (utile en test).
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// RequestIDMiddleware génère un identifiant par requête. L'en-tête entrant
// X-Request-Id n'est jamais repris tel quel : un client ne choisit pas
// l'identifiant qui apparaîtra dans nos logs et notre audit.
func RequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := newID()
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// LogMiddleware journalise chaque requête en JSON structuré.
func LogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.InfoContext(r.Context(), "http request",
			"request_id", RequestID(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// RecoverMiddleware transforme une panique en 500 sans fuite d'information.
func RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				slog.ErrorContext(r.Context(), "panic", "value", fmt.Sprint(v), "stack", string(debug.Stack()))
				WriteError(w, r, errors.New("panic"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// SecurityHeaders ajoute les en-têtes de sécurité de base d'une API JSON.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
