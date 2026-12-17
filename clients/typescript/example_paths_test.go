package typescript

import (
	"fmt"
	"os"
	"path/filepath"
)

// ExampleDefaultSpecPath shows the location of the OpenAPI document the TypeScript
// client is generated from. The file name is stable and the file exists in the
// repository checkout.
func ExampleDefaultSpecPath() {
	path := DefaultSpecPath()
	_, err := os.Stat(path)
	fmt.Println(filepath.Base(path), err == nil)
	// Output: openapi.json true
}

// ExampleDefaultOutputPath shows where the generated TypeScript client is written:
// src/index.ts inside clients/typescript.
func ExampleDefaultOutputPath() {
	path := DefaultOutputPath()
	dir := filepath.Base(filepath.Dir(path))
	fmt.Println(filepath.ToSlash(filepath.Join(dir, filepath.Base(path))))
	// Output: src/index.ts
}
