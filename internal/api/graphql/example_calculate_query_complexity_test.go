package graphql_test

import (
	"fmt"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/sorotrail/sorobeacon/internal/api/graphql"
)

// ExampleCalculateQueryComplexity scores a parsed GraphQL document. Each field
// contributes 1, and a field carrying a "limit" argument multiplies the cost of
// its nested children by that limit. Here "stats" plus its two leaf fields score
// 1 + 2 = 3.
func ExampleCalculateQueryComplexity() {
	const query = `query Stats { stats { monitors rules } }`

	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil {
		fmt.Println("parse:", err)
		return
	}

	fmt.Println(graphql.CalculateQueryComplexity(doc, nil))
	// Output: 3
}
