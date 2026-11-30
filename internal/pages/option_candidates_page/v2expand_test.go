package option_candidates_page

import (
	"context"
	"encoding/json"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// expandRefs turns a list of badge indexes into the badge objects of the dictionary; an absent list is [].
func expandRefs(v any, badgeDefs []any) []any {
	out := []any{}
	list, _ := v.([]any)
	for _, n := range list {
		i, _ := n.(json.Number).Int64()
		out = append(out, badgeDefs[i])
	}
	return out
}

func expandPair(row obj, key string) {
	p, ok := row[key].(obj)
	if !ok {
		return
	}
	for _, k := range []string{"sub", "gap"} {
		if _, ok := p[k]; !ok {
			p[k] = nil
		}
	}
}

// expandField is the v1 field object of a v2 field array.
func expandField(a []any, fieldDefs, badgeDefs []any) obj {
	i, _ := a[0].(json.Number).Int64()
	def := fieldDefs[i].(obj)
	f := obj{"id": def["id"], "label": def["label"], "hint": def["hint"], "value": a[1], "gap": nil, "badges": []any{}}
	if len(a) > 2 {
		f["gap"] = a[2]
		f["badges"] = expandRefs(a[3], badgeDefs)
	}
	return f
}

// expandTiersV2 turns a decoded v2 tier view into the v1 shape (the dictionaries back in place of their indexes
// and the left-out nulls and empty lists put back). The dropped row field company is not restored, nor are the
// parts of a row the web does not read in its layout (a left-out contract or pair stays absent).
func expandTiersV2(tv obj) {
	badgeDefs, _ := tv["badge_defs"].([]any)
	fieldDefs, _ := tv["field_defs"].([]any)
	delete(tv, "badge_defs")
	delete(tv, "field_defs")
	for _, t := range arr(tv, "tiers") {
		for _, r := range arr(t.(obj), "rows") {
			row := r.(obj)
			for _, k := range []string{"margin", "below_spot", "premium"} {
				expandPair(row, k)
			}
			row["badges"] = expandRefs(row["badges"], badgeDefs)
			row["notes"] = expandRefs(row["notes"], badgeDefs)
			if _, ok := row["line"]; !ok {
				row["line"] = nil
			}
			fields := []any{}
			for _, f := range arr(row, "fields") {
				fields = append(fields, expandField(f.([]any), fieldDefs, badgeDefs))
			}
			row["fields"] = fields
		}
	}
}

// buildV1 is the page in the v1 shape (page.option_candidates_page.v1), as Build wrote it before v2: the view
// model Build sends in the v2 shape.
func buildV1(ctx context.Context, c Config, series store.SeriesReader, day contracts.Day, at time.Time) ([]byte, error) {
	vm, err := buildModel(ctx, c, series, day, at)
	if err != nil {
		return nil, err
	}
	return json.Marshal(vm)
}

// buildBoth builds the view model once and returns the page in the v1 shape and as Build sends it (v2).
func buildBoth(ctx context.Context, c Config, series store.SeriesReader, day contracts.Day, at time.Time) (v1, v2 []byte, err error) {
	vm, err := buildModel(ctx, c, series, day, at)
	if err != nil {
		return nil, nil, err
	}
	if v1, err = json.Marshal(vm); err != nil {
		return nil, nil, err
	}
	v2, err = json.Marshal(pageV2Of(vm))
	return v1, v2, err
}
