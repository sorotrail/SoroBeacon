package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/sorotrail/sorobeacon/internal/auth"
	"github.com/sorotrail/sorobeacon/internal/notify"
	"github.com/sorotrail/sorobeacon/internal/rules"
)

// ExampleNew wires a minimal API server with an in-memory test store, the
// default notifier factory and a discard logger. The server is ready to have
// its routes mounted.
func ExampleNew() {
	srv := New(&fakeStore{}, rules.NewRegistry(), notify.DefaultFactory(), nil, discardLogger())
	fmt.Println(srv != nil)
	// Output: true
}

// ExampleAuditMiddleware shows a channel create request recorded by the audit
// middleware: the create succeeds with 201 Created and one audit entry is
// written for the new channel.
func ExampleAuditMiddleware() {
	st := &auditFakeStore{}
	r := chi.NewRouter()
	r.Use(AuditMiddleware(st, discardLogger()))
	r.Post("/channels", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":7}`))
	})

	req := httptest.NewRequest(http.MethodPost, "/channels", strings.NewReader(`{"name":"ops"}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	fmt.Println(rec.Code, len(st.created), st.created[0].Action, st.created[0].TargetID)
	// Output: 201 1 create 7
}

// ExampleAuditMiddlewareWithOptions shows how the audit middleware is installed
// in the API handler chain, with proxy-header trust enabled so the recorded
// source IP is read from X-Forwarded-For behind a trusted proxy. Reads pass
// straight through untouched — only a create, update or delete on a matched
// route is recorded — so this GET reaches the wrapped handler with nothing
// written to the store.
func ExampleAuditMiddlewareWithOptions() {
	const trustForwardedFor = true
	mw := AuditMiddlewareWithOptions(&fakeStore{}, trustForwardedFor, discardLogger())
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("listed"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	fmt.Println(rec.Body.String())
	// Output: listed
}

// ExampleAuthMiddleware shows a token-protected API route. Once a token is
// configured, a request carrying it is served, while one without a credential
// is answered with 401 Unauthorized.
func ExampleAuthMiddleware() {
	authn := auth.New([]string{"s3cret-token"}, 0)
	protected := AuthMiddleware(authn, discardLogger())(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

	authorized := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
	authorized.Header.Set("Authorization", "Bearer s3cret-token")
	authorizedRec := httptest.NewRecorder()
	protected.ServeHTTP(authorizedRec, authorized)

	anonymous := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
	anonymousRec := httptest.NewRecorder()
	protected.ServeHTTP(anonymousRec, anonymous)

	fmt.Println(authorizedRec.Code, anonymousRec.Code)
	// Output: 200 401
}

// ExampleCORSMiddleware shows a browser-facing route that allows the
// dashboard's origin. An allowed origin is echoed back in the
// Access-Control-Allow-Origin header; any other origin receives no CORS
// headers and the browser blocks the response.
func ExampleCORSMiddleware() {
	mw := CORSMiddleware(CORSConfig{Origins: []string{"https://dash.example"}})
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("alerts"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/alerts", nil)
	req.Header.Set("Origin", "https://dash.example")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	fmt.Println(rec.Header().Get("Access-Control-Allow-Origin"))
	// Output: https://dash.example
}

// ExampleFormatETag shows the strong entity tag computed for a list query. The
// tag folds in every input that changes the answer — tenant workspace, route
// path, sorted query parameters and the backend change-detector key — so it
// changes whenever any of them does.
func ExampleFormatETag() {
	etag := FormatETag("default", "/api/v1/alerts", "limit=50", "rev-42")
	fmt.Println(etag)
	// Output: "dd49f6b8ceb320f576ed26644019f135"
}
