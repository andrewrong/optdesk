package settingsform

import (
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute/settingsapi"
)

const paramPrefix = "param."

// Parse reads the param.<key>, row, excluded and confirm fields. A key not in
// the registry and an id not in shown are refused; a posted value is
// normalized through the registry and kept only when it differs from cur. A
// row without an excluded entry is included. A field not posted is unchanged.
func (f form) Parse(values map[string][]string, shown []int64, cur settingsapi.FormState) (settingsapi.FormChange, error) {
	var out settingsapi.FormChange
	params, err := f.parseParams(values, cur.Params)
	if err != nil {
		return out, err
	}
	out.Params = params
	if err := f.validate(out.Params, cur.Params); err != nil {
		return out, fmt.Errorf("settings form: %w", err)
	}

	isShown := map[int64]bool{}
	for _, id := range shown {
		isShown[id] = true
	}
	rows, err := ids(values["row"], isShown)
	if err != nil {
		return out, err
	}
	excl, err := ids(values["excluded"], isShown)
	if err != nil {
		return out, err
	}
	checked := map[int64]bool{}
	for _, id := range excl {
		checked[id] = true
	}
	for _, id := range rows {
		if checked[id] != cur.Exclusions[id] {
			if out.Exclusions == nil {
				out.Exclusions = map[int64]bool{}
			}
			out.Exclusions[id] = checked[id]
		}
	}
	for _, v := range values["confirm"] {
		if v == "1" {
			out.Confirm = true
		}
	}
	return out, nil
}

// ids reads decimal instrument ids and refuses one that is not shown.
func ids(texts []string, shown map[int64]bool) ([]int64, error) {
	var out []int64
	for _, t := range texts {
		id, err := strconv.ParseInt(t, 10, 64)
		if err != nil || !shown[id] {
			return nil, fmt.Errorf("settings form: instrument %q not shown", t)
		}
		out = append(out, id)
	}
	return out, nil
}

// validate resolves the stored texts with the posted changes laid over them
// and asks the registry for the combination rules.
func (f form) validate(changes []settingsapi.FormField, stored map[string]string) error {
	merged := make(map[string]string, len(stored)+len(changes))
	maps.Copy(merged, stored)
	for _, c := range changes {
		merged[c.Key] = c.Text
	}
	return f.p.Validate(f.p.Resolve(merged))
}

// parseParams refuses a key outside the registry, normalizes each posted value
// and returns the fields that differ from the stored texts, in registry order.
func (f form) parseParams(values map[string][]string, stored map[string]string) ([]settingsapi.FormField, error) {
	known := map[string]bool{}
	specs := f.p.Specs()
	for _, s := range specs {
		known[s.Key] = true
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if k, ok := strings.CutPrefix(name, paramPrefix); ok && !known[k] {
			return nil, fmt.Errorf("settings form: unknown key %q", k)
		}
	}
	var out []settingsapi.FormField
	for _, s := range specs {
		vs, ok := values[paramPrefix+s.Key]
		if !ok || len(vs) == 0 {
			continue
		}
		text, err := f.p.Normalize(s.Key, vs[0])
		if err != nil {
			return nil, fmt.Errorf("settings form: %s: %w", s.Key, err)
		}
		if text != stored[s.Key] {
			out = append(out, settingsapi.FormField{Key: s.Key, Text: text})
		}
	}
	return out, nil
}
