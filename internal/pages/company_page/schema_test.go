package company_page_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/pages/company_page"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
)

func TestCompanyPageMatchesItsSchema(t *testing.T) {
	t.Parallel()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	c.UseLoader(pagestest.FileLoader{})
	schema, err := c.Compile("https://optdesk.invalid/schemas/page.company_page.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	noValuation, chooser, japan := input(t, "141.83"), input(t, "141.83"), input(t, "141.83")
	noValuation.Valuation = fakeValuation{}
	chooser.Key, japan.Key = "", "JP:7203"
	for name, in := range map[string]company_page.Input{
		"full": input(t, "141.83"), "no valuation": noValuation, "chooser": chooser, "japan": japan,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, err := company_page.Build(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(inst); err != nil {
				t.Fatalf("%v\n%s", err, b)
			}
		})
	}
}
