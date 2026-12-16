package graphql_test

import (
	"fmt"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleValidateAndHashDocument normalizes and hashes a document in one step.
// Passing an empty expectedHash simply returns the computed hash; passing a
// previously computed hash asserts the document still matches. Because the
// document is normalized first, a differently formatted but equivalent query
// validates against the same hash.
func ExampleValidateAndHashDocument() {
	const query = `{ stats { monitors } }`

	// With no expected hash, the computed hash is returned.
	_, hash, err := graphql.ValidateAndHashDocument(query, "")
	if err != nil {
		fmt.Println("compute:", err)
		return
	}

	// A re-indented but equivalent document validates against that hash.
	_, _, err = graphql.ValidateAndHashDocument("{\n  stats {\n    monitors\n  }\n}", hash)
	fmt.Println("matches:", err == nil)

	// A different document does not.
	_, _, err = graphql.ValidateAndHashDocument(`{ stats { rules } }`, hash)
	fmt.Println("mismatch rejected:", err != nil)

	// Output:
	// matches: true
	// mismatch rejected: true
}
