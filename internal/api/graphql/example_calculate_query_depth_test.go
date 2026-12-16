package graphql_test

import (
	"fmt"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleCalculateQueryDepth reports the maximum field-nesting depth of a
// parsed GraphQL document. Here "stats" is depth 1 and its leaf fields
// "monitors" and "rules" are depth 2, so the deepest path is 2. This is the
// value compared against ServerConfig.MaxDepth to reject overly nested queries.
func ExampleCalculateQueryDepth() {
	const query = `query Stats { stats { monitors rules } }`

	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil {
		fmt.Println("parse:", err)
		return
	}

	fmt.Println(graphql.CalculateQueryDepth(doc))
	// Output: 2
}
