package typescript

import (
	"fmt"
	"os"
	"path/filepath"
)

// ExamplePackageDir shows how PackageDir locates the generator's own directory, so
// relative assets can be found whatever the working directory of the process is.
func ExamplePackageDir() {
	_, err := os.Stat(filepath.Join(PackageDir(), "generator.go"))
	fmt.Println(err == nil)
	// Output: true
}
