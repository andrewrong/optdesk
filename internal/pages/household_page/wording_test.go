package household_page_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/glossary_page"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
)

// fixtureNames are the line names that internal/compute/pagefig writes in English (another module), and
// are tickers, account aliases and units of the fixtures: names, not wording.
var fixtureNames = []string{"AAA", "BBB", "CCC", "HHH", "XYZ", "USD", "JPY", "main", "wife", "daughter", "Cash after all assignments", "Cash after assignment", "Net value", "Premium this month", "Underlying down", "short put", "short 2 put", "100 sh", "50 sh", "P50", "tn", "bn", "bp", "pp"} //nolint:lll // escaped Chinese literal

// covers: A1
func TestWordingFollowsGlossaryOther(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no testdata: %v", err)
	}
	docs := map[string][]byte{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		docs[f] = b
	}
	for _, p := range pagestest.WordingProblems(pagestest.TermsOf(glossary_page.Terms()), docs, fixtureNames...) {
		t.Error(p)
	}
}
