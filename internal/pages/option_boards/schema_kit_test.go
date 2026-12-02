package option_boards

import (
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/pages/pagestest"
)

const (
	schemaHost = "https://optdesk.invalid/schemas/"
)

func compileSchema(t *testing.T, file string) *jsonschema.Schema {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	c.UseLoader(pagestest.FileLoader{})
	s, err := c.Compile(schemaHost + file)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
