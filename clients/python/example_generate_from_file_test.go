package python

import (
	"bytes"
	"fmt"
	"log"
	"path/filepath"
)

// ExampleDefaultOutputPath shows where the generated Python client is written: the
// __init__.py of the sorobeacon package inside clients/python.
func ExampleDefaultOutputPath() {
	path := DefaultOutputPath()
	dir := filepath.Base(filepath.Dir(path))
	fmt.Println(filepath.ToSlash(filepath.Join(dir, filepath.Base(path))))
	// Output: sorobeacon/__init__.py
}

// ExampleGenerateFromFile shows the usual entry point: read the checked-in OpenAPI
// spec from disk and generate the deterministic Python client source. The output
// begins with the generated-file banner and defines the SoroBeaconClient class.
func ExampleGenerateFromFile() {
	src, err := GenerateFromFile(DefaultSpecPath())
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(bytes.HasPrefix(src, []byte("# Code generated")))
	fmt.Println(bytes.Contains(src, []byte("class SoroBeaconClient")))
	// Output:
	// true
	// true
}
