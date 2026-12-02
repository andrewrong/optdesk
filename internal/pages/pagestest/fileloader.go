// Package pagestest holds helpers shared by the tests of the page packages. It is imported by _test.go files only.
package pagestest

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	schemaHost = "https://optdesk.invalid/schemas/"
	// schemaDir is relative to the package under test; every internal/pages/<pkg> has the same depth.
	schemaDir = "../../../contracts/schemas/"
)

// FileLoader loads the contract schemas from contracts/schemas for a jsonschema compiler.
type FileLoader struct{}

// Load reads the schema file named by a https://optdesk.invalid/schemas/ url.
func (FileLoader) Load(url string) (any, error) {
	file, ok := strings.CutPrefix(url, schemaHost)
	if !ok || strings.ContainsAny(file, "/\\") {
		return nil, fmt.Errorf("unexpected schema url %q", url)
	}
	b, err := os.ReadFile(schemaDir + file)
	if err != nil {
		return nil, err
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(b))
}
