package graphql_test

import (
	"fmt"
	"io"
	"log/slog"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleNewResolver wires a store and a logger into a resolver, which then
// exposes the root query resolver that the GraphQL handler dispatches against.
// A real caller passes a live store.Store; a nil store is used here to keep the
// example self-contained.
func ExampleNewResolver() {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	resolver := graphql.NewResolver(nil, logger)

	fmt.Printf("resolver has root query: %t\n", resolver.Query() != nil)
	// Output: resolver has root query: true
}
