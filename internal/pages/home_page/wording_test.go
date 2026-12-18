package home_page_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/glossary_page"
	"github.com/andrewrong/optdesk/internal/pages/home_page"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
)

func TestWordingFollowsGlossaryOther(t *testing.T) {
	t.Parallel()
	docs := map[string][]byte{}
	for _, name := range []string{"overview_ok", "overview_gaps", "overview_many_gaps", "overview_options_nosay"} {
		in := inputFrom(t, name)
		b, err := home_page.Compose(in, fixedNow)
		if err != nil {
			t.Fatal(err)
		}
		own, err := pagestest.OwnTexts(b, in.Household, in.Companies, in.Macro, in.Market, in.Options, []byte(`["`+in.Title+`","`+in.Say+`","Report"]`))
		if err != nil {
			t.Fatal(err)
		}
		docs[name] = own
	}
	for _, p := range pagestest.WordingProblems(pagestest.TermsOf(glossary_page.Terms()), docs, "run-test", "build-test", "scope-test", "UTC") {
		t.Error(p)
	}
}
