package graphql_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleNewHandler builds the GraphQL HTTP handler from a resolver and a
// server config, then sends a minimal query to /graphql. With no store wired
// in, the handler answers with its built-in schema response.
func ExampleNewHandler() {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	resolver := graphql.NewResolver(nil, logger)
	handler := graphql.NewHandler(resolver, graphql.DefaultServerConfig())

	req := httptest.NewRequest(
		http.MethodPost,
		"/graphql",
		strings.NewReader(`{"query":"{ stats { monitors } }"}`),
	)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	fmt.Println("status:", rec.Code)
	fmt.Println("content-type:", rec.Header().Get("Content-Type"))
	fmt.Println("body:", strings.TrimSpace(rec.Body.String()))
	// Output:
	// status: 200
	// content-type: application/json
	// body: {"data":{"__schema":{"queryType":{"name":"Query"}}}}
}
