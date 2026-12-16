package graphql_test

import (
	"fmt"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleDefaultServerConfig shows the defaults applied to a GraphQL server when
// no overrides are supplied: the playground is off, ad-hoc queries are allowed,
// and depth and complexity limits guard against abusive documents.
func ExampleDefaultServerConfig() {
	cfg := graphql.DefaultServerConfig()

	fmt.Printf("playground enabled: %t\n", cfg.EnablePlayground)
	fmt.Printf("max depth: %d\n", cfg.MaxDepth)
	fmt.Printf("max complexity: %d\n", cfg.MaxComplexity)
	fmt.Printf("allowlist only: %t\n", cfg.AllowlistOnly)
	// Output:
	// playground enabled: false
	// max depth: 10
	// max complexity: 1000
	// allowlist only: false
}
