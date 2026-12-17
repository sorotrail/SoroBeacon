package python

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// ExampleDefaultSpecPath shows the location of the OpenAPI document the Python
// client is generated from. The file name is stable and the file exists in the
// repository checkout.
func ExampleDefaultSpecPath() {
	path := DefaultSpecPath()
	_, err := os.Stat(path)
	fmt.Println(filepath.Base(path), err == nil)
	// Output: openapi.json true
}

// ExampleGenerate shows generating the Python client from OpenAPI JSON bytes that are
// already in memory, instead of from a path on disk. Generating twice from the same
// bytes gives identical output, so the checked-in client can be verified against it.
func ExampleGenerate() {
	spec, err := os.ReadFile(DefaultSpecPath())
	if err != nil {
		log.Fatal(err)
	}
	first, err := Generate(spec)
	if err != nil {
		log.Fatal(err)
	}
	second, err := Generate(spec)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(bytes.Equal(first, second))
	// Output: true
}
