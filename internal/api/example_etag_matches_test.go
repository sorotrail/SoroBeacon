package api_test

import (
	"fmt"

	"github.com/sorotrail/sorobeacon/internal/api"
)

// ExampleETagMatches checks an If-None-Match header against the ETag of the
// current representation. A weak validator and the wildcard both match the
// strong tag; a different tag does not.
func ExampleETagMatches() {
	const etag = `"abc123"`

	fmt.Println("exact:", api.ETagMatches(`"abc123"`, etag))
	fmt.Println("weak:", api.ETagMatches(`W/"abc123"`, etag))
	fmt.Println("wildcard:", api.ETagMatches(`*`, etag))
	fmt.Println("list:", api.ETagMatches(`"other", "abc123"`, etag))
	fmt.Println("different:", api.ETagMatches(`"other"`, etag))
	// Output:
	// exact: true
	// weak: true
	// wildcard: true
	// list: true
	// different: false
}
