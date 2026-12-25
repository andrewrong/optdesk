package computefigures

import (
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// familySpec is one [[family]] table of job.toml: the figures of a family and the inputs each of them requires.
type familySpec struct {
	Name    string      `toml:"name"`
	Figures []string    `toml:"figures"`
	Inputs  []inputSpec `toml:"inputs"`
	// Gates are the datasets of the inputs without which a figure of the family cannot run; the other inputs only
	// wake it.
	Gates []string `toml:"gates"`
}

// windowsByName are the calendar days read before the as-of day that a declaration may name.
var windowsByName = map[string]int{
	"hv":         70,
	"volatility": 240, // the 141 closes of the forecast error are about 215 calendar days
	"technicals": 140,
}

// inputSpec is one declared input: a dataset, the template of its key and the name of its window ("": from the
// figure's rule).
type inputSpec struct {
	Dataset string `toml:"dataset"`
	Key     string `toml:"key"`
	Window  string `toml:"window"`
}

func (j *job) family(figure string) familySpec {
	for _, f := range j.m.Family {
		if slices.Contains(f.Figures, figure) {
			return f
		}
	}
	return familySpec{}
}

func (j *job) familyOf(figure string) []inputSpec { return j.family(figure).Inputs }

// seriesOf are the series of a figure computed on FRED series.
func (j *job) seriesOf(figure, subj string) []string {
	switch figure {
	case j.m.IvRv20:
		if id, ok := j.m.IvRv20Series[subj]; ok {
			return []string{id}
		}
	case j.m.Ease.ID:
		return j.m.Ease.Series
	}
	if ms, ok := j.marketSpec(figure, subj); ok {
		return ms.Series
	}
	return nil
}

// barsKey is the key the bars of an underlying are planned under.
func (j *job) barsKey(name string) string {
	if j.barKey != nil {
		return j.barKey(name)
	}
	return name
}

// declared are the inputs the figure of one subject requires, in the order of the declaration.
func (j *job) declared(figure, subj string) []contracts.ExpectedKey {
	return j.keysOf(j.familyOf(figure), figure, subj)
}

// keysOf are the keys the declarations name for the figure of subj.
func (j *job) keysOf(inputs []inputSpec, figure, subj string) []contracts.ExpectedKey {
	var out []contracts.ExpectedKey
	add := func(dataset, key string) {
		out = append(out, contracts.ExpectedKey{DatasetID: dataset, SubjectKey: key})
	}
	for _, in := range inputs {
		switch other, isOther := strings.CutPrefix(in.Key, "{bars:"); {
		case in.Key == "{series}":
			for _, id := range j.seriesOf(figure, subj) {
				add(in.Dataset, id)
			}
		case in.Key == "{bars}":
			add(in.Dataset, j.barsKey(subj))
		case isOther:
			add(in.Dataset, j.barsKey(strings.TrimSuffix(other, "}")))
		default:
			add(in.Dataset, strings.ReplaceAll(in.Key, "{subject}", subj))
		}
	}
	return out
}

// windowDays is the calendar days of the input of dataset the figure reads before its day.
func (j *job) windowDays(figure, dataset string) int {
	for _, in := range j.familyOf(figure) {
		if days, ok := windowsByName[in.Window]; ok && in.Dataset == dataset {
			return days
		}
	}
	return lookbackDays(j.rule[figure])
}
