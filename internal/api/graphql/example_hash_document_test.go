package graphql_test

import (
	"fmt"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleHashDocument returns the canonical SHA-256 hex digest of a normalized
// document. The digest is deterministic, so the same input always yields the
// same operation identifier used to key the persisted-query allowlist.
func ExampleHashDocument() {
	const normalized = "query DashboardStats { stats { monitors } }"

	fmt.Println(graphql.HashDocument(normalized))
	// Output: 6e632b241675e6db11b61dc8a09dfaa63aa212efbd20674cb0a3a39076af9a64
}
