package graphql_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExamplePlaygroundHandler serves the GraphQL Playground UI configured to send
// its queries to the given endpoint path.
func ExamplePlaygroundHandler() {
	handler := graphql.PlaygroundHandler("/graphql")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	fmt.Println("status:", rec.Code)
	fmt.Println("mentions endpoint:", strings.Contains(rec.Body.String(), "/graphql"))
	// Output:
	// status: 200
	// mentions endpoint: true
}
