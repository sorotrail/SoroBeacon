package typescript

import (
	"bytes"
	"fmt"
	"log"
	"os"
)

// ExampleGenerateFromFile shows the usual entry point: read the checked-in
// OpenAPI spec from disk and generate the deterministic TypeScript client
// source. The output always begins with the generated-file banner and defines
// the SoroBeaconClient class.
func ExampleGenerateFromFile() {
	src, err := GenerateFromFile(DefaultSpecPath())
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(bytes.Contains(src, []byte("export class SoroBeaconClient")))
	// Output: true
}

// ExampleGenerate shows generating the TypeScript client from OpenAPI JSON
// bytes already held in memory, rather than from a path on disk. The emitted
// source is deterministic and starts with the "// Code generated" banner.
func ExampleGenerate() {
	spec, err := os.ReadFile(DefaultSpecPath())
	if err != nil {
		log.Fatal(err)
	}
	src, err := Generate(spec)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(bytes.HasPrefix(src, []byte("// Code generated")))
	// Output: true
}
