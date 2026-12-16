package graphql_test

import (
	"fmt"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleNormalizeDocument shows that NormalizeDocument collapses superficial
// differences in whitespace, indentation, and layout into a single canonical
// form. Because both documents below describe the same selection, they
// normalize to byte-for-byte identical strings, which is what lets persisted
// operations be identified by a stable hash.
func ExampleNormalizeDocument() {
	compact, err := graphql.NormalizeDocument("{ stats { monitors rules } }")
	if err != nil {
		fmt.Println("compact:", err)
		return
	}

	spread, err := graphql.NormalizeDocument(`
		{
			stats {
				monitors
				rules
			}
		}
	`)
	if err != nil {
		fmt.Println("spread:", err)
		return
	}

	fmt.Println(compact == spread)
	// Output: true
}
