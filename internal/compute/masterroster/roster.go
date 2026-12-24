// Package masterroster is the embedded list of the managers whose 13F filings are kept, with its parser. It is
// pure data: it reads no network and no database.
package masterroster

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/contracts"
)

//go:embed roster.toml
var rosterBytes []byte

// Link is one CIK of a manager's chain and the report periods it covers, both ends inclusive; an empty end is
// open. NameMatch is a word the filer name on the cover must hold, in any case. ManagerPrefix, when set, says
// that only the rows of the included managers whose name starts with it are the manager's.
type Link struct {
	CIK           string        `toml:"cik"`
	From          contracts.Day `toml:"from"`
	To            contracts.Day `toml:"to"`
	NameMatch     string        `toml:"name_match"`
	ManagerPrefix string        `toml:"manager_prefix"`
}

// Manager is one entry of the list.
type Manager struct {
	Slug           string   `toml:"slug"`
	Firm           string   `toml:"firm"`
	NameZH         string   `toml:"name_zh"`
	StyleGroup     string   `toml:"style_group"`
	Chain          []Link   `toml:"chain"`
	ExcludedCUSIPs []string `toml:"excluded_cusips"`
}

// Roster returns the embedded list.
func Roster() ([]Manager, error) { return Parse(rosterBytes) }

// managerCount is the number of managers a list holds.
const managerCount = 16

var cikRE = regexp.MustCompile(`^[0-9]{1,10}$`)

// Parse reads a list in the form of the embedded file and checks it: 16 managers, distinct slugs, and for each a
// chain of CIKs of 1 to 10 digits whose periods do not overlap. An error names the manager.
func Parse(data []byte) ([]Manager, error) {
	var file struct {
		Managers []Manager `toml:"manager"`
	}
	if err := toml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("masterroster: %w", err)
	}
	seen := map[string]bool{}
	for i, m := range file.Managers {
		if m.Slug == "" {
			return nil, fmt.Errorf("masterroster: manager %d has no slug", i+1)
		}
		if seen[m.Slug] {
			return nil, fmt.Errorf("masterroster: slug %q is used twice", m.Slug)
		}
		seen[m.Slug] = true
		if err := checkChain(m.Chain); err != nil {
			return nil, fmt.Errorf("masterroster: manager %q: %w", m.Slug, err)
		}
	}
	if len(file.Managers) != managerCount {
		return nil, fmt.Errorf("masterroster: %d managers, want %d", len(file.Managers), managerCount)
	}
	return file.Managers, nil
}

// checkChain checks each link and that no two links cover the same period.
func checkChain(chain []Link) error {
	if len(chain) == 0 {
		return errors.New("no CIK")
	}
	for i, l := range chain {
		if !cikRE.MatchString(l.CIK) {
			return fmt.Errorf("CIK %q is not 1 to 10 digits", l.CIK)
		}
		if l.NameMatch == "" {
			return fmt.Errorf("CIK %s has no name_match", l.CIK)
		}
		for _, d := range []contracts.Day{l.From, l.To} {
			if _, err := time.Parse(time.DateOnly, string(d)); d != "" && err != nil {
				return fmt.Errorf("CIK %s: %q is not a day", l.CIK, d)
			}
		}
		if l.From != "" && l.To != "" && l.From > l.To {
			return fmt.Errorf("CIK %s: from %s is after to %s", l.CIK, l.From, l.To)
		}
		for _, o := range chain[:i] {
			if overlap(l, o) {
				return fmt.Errorf("CIKs %s and %s overlap", o.CIK, l.CIK)
			}
		}
	}
	return nil
}

// overlap reports whether some period is covered by both links.
func overlap(a, b Link) bool {
	before := func(x, y Link) bool { return x.To != "" && y.From != "" && x.To < y.From }
	return !before(a, b) && !before(b, a)
}
