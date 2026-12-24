package option_candidates_page

import "encoding/json"

// The v2 transfer shape of short_put_tiers (R-optdesk-23, page.option_candidates_page.v2). The builder still
// makes the v1 tiersView; tiersV2Of turns it into the shape that is sent:
//   - the code/label/gloss of every badge is written once in badge_defs and a row or field badge is its index;
//   - the id/label/hint of every field is written once in field_defs and a field is the array
//     [def, value] or [def, value, gap, badge indexes], def being its index;
//   - the row field company, which the web never reads, is dropped;
//   - a row keeps only what the web reads of it in the layout of its view (uses): with by_company, a folded row
//     is its id and line and a row no block names is its id, unless the overview has it in range; a shown row has
//     no line, and a grey row of the tier layout has no fields;
//   - an empty badges/notes, a null line and a null pair sub or gap are left out.
// Every text the page shows is kept (bigfixture_test.go compares what the web shows of v1 and v2).

// badgeDef is a badge as written in badge_defs.
type badgeDef struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Gloss string `json:"gloss"`
	Tone  string `json:"tone"`
}

// fieldDef is a field as written in field_defs.
type fieldDef struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	Hint  *string `json:"hint"`
}

// defs builds the two dictionaries of one tier view, in the order of first use.
type defs struct {
	badges  []badgeDef
	badgeAt map[badgeDef]int
	fields  []fieldDef
	fieldAt map[string]int // keyed by the JSON of the def, the hint being a pointer
}

func newDefs() *defs {
	return &defs{badges: []badgeDef{}, badgeAt: map[badgeDef]int{}, fields: []fieldDef{}, fieldAt: map[string]int{}}
}

func (d *defs) badge(b badgeView) int {
	k := badgeDef(b)
	if i, ok := d.badgeAt[k]; ok {
		return i
	}
	d.badges = append(d.badges, k)
	d.badgeAt[k] = len(d.badges) - 1
	return len(d.badges) - 1
}

func (d *defs) field(f fieldView) int {
	k := fieldDef{ID: f.ID, Label: f.Label, Hint: f.Hint}
	key, _ := json.Marshal(k)
	if i, ok := d.fieldAt[string(key)]; ok {
		return i
	}
	d.fields = append(d.fields, k)
	d.fieldAt[string(key)] = len(d.fields) - 1
	return len(d.fields) - 1
}

func (d *defs) badgeRefs(in []badgeView) []int {
	if len(in) == 0 {
		return nil
	}
	out := make([]int, len(in))
	for i, b := range in {
		out[i] = d.badge(b)
	}
	return out
}

// fieldV2 is a field of a row: [def, value] or [def, value, gap, badges].
type fieldV2 struct {
	Def    int
	Value  *string
	Gap    *gap
	Badges []int
}

func (f fieldV2) MarshalJSON() ([]byte, error) {
	if f.Gap == nil && len(f.Badges) == 0 {
		return json.Marshal([]any{f.Def, f.Value})
	}
	badges := f.Badges
	if badges == nil {
		badges = []int{}
	}
	return json.Marshal([]any{f.Def, f.Value, f.Gap, badges})
}

// pairV2 is a pairView without a null sub or gap.
type pairV2 struct {
	Main string  `json:"main"`
	Sub  *string `json:"sub,omitempty"`
	Gap  *gap    `json:"gap,omitempty"`
}

func pairV2Of(p pairView) *pairV2 { return &pairV2{Main: p.Main, Sub: p.Sub, Gap: p.Gap} }

// tierRowV2 is a row with only the parts the web reads in the layout of its tier view (see uses): a folded row
// of the company blocks is its id and line; any other shown row has its contract, pairs, badges and notes, and
// either its fields (what its expansion shows) or its line (the expansion of a grey row of the tier layout).
type tierRowV2 struct {
	ID        string        `json:"id"`
	Contract  *contractView `json:"contract,omitempty"`
	Margin    *pairV2       `json:"margin,omitempty"`
	BelowSpot *pairV2       `json:"below_spot,omitempty"`
	Premium   *pairV2       `json:"premium,omitempty"`
	Badges    []int         `json:"badges,omitempty"`
	Notes     []int         `json:"notes,omitempty"`
	Fields    []fieldV2     `json:"fields,omitempty"`
	Line      *string       `json:"line,omitempty"`
	Tier      *tierBadge    `json:"tier,omitempty"`
}

// tierViewV2 is a tier whose rows are v2 rows; the other fields are those of tierView.
type tierViewV2 struct {
	tierView
	Rows []tierRowV2 `json:"rows"`
}

// tiersViewV2 is the v2 tier view: the tiers hold v2 rows and the two dictionaries are what their indexes mean.
type tiersViewV2 struct {
	tiersView
	BadgeDefs []badgeDef   `json:"badge_defs"`
	FieldDefs []fieldDef   `json:"field_defs"`
	Tiers     []tierViewV2 `json:"tiers"`
}

// use is what the web reads of one row: its cells (contract, pairs, badges, notes), its fields, its line.
type use struct{ cells, fields, line bool }

// uses says what the web reads of each row of v (web/src/pages/candidates: TierView, CompanyBlock, DataRow,
// Overview). A row the overview has in range is drawn with its cells and opens to its fields, in either layout.
// With by_company the tiers are not drawn: a row named by a block's row_ids is drawn with its cells and opens to
// its fields, a row of a block's fold is its line, and any other row is not drawn. Without by_company every row of
// a tier is drawn with its cells and opens to its line when it sits in a collapsed tier without a tier of its
// own, to its fields otherwise.
func uses(v *tiersView) func(t tierView, r tierRow) use {
	inRange := v.inRangeIDs()
	if v.ByCompany == nil {
		return func(t tierView, r tierRow) use {
			wide := r.Tier == nil && t.Collapsed
			return use{cells: true, fields: !wide || inRange[r.ID], line: wide}
		}
	}
	shown, folded := map[string]bool{}, map[string]bool{}
	for _, b := range v.ByCompany.Blocks {
		for _, id := range b.RowIDs {
			shown[id] = true
		}
		if b.Folded != nil {
			for _, id := range b.Folded.RowIDs {
				folded[id] = true
			}
		}
	}
	return func(_ tierView, r tierRow) use {
		full := shown[r.ID] || inRange[r.ID]
		return use{cells: full, fields: full, line: folded[r.ID]}
	}
}

// inRangeIDs are the ids of the rows the overview of v has in range.
func (v *tiersView) inRangeIDs() map[string]bool {
	ids := map[string]bool{}
	if v.Overview == nil {
		return ids
	}
	for _, g := range v.Overview.Groups {
		for _, r := range g.Rows {
			if r.InRange {
				ids[r.ID] = true
			}
		}
	}
	return ids
}

func (d *defs) row(r tierRow, u use) tierRowV2 {
	out := tierRowV2{ID: r.ID}
	if u.cells {
		ct := r.Contract
		out.Contract, out.Margin, out.BelowSpot, out.Premium = &ct, pairV2Of(r.Margin), pairV2Of(r.BelowSpot), pairV2Of(r.Premium)
		out.Badges, out.Notes, out.Tier = d.badgeRefs(r.Badges), d.badgeRefs(r.Notes), r.Tier
	}
	if u.fields {
		out.Fields = make([]fieldV2, len(r.Fields))
		for i, f := range r.Fields {
			out.Fields[i] = fieldV2{Def: d.field(f), Value: f.Value, Gap: f.Gap, Badges: d.badgeRefs(f.Badges)}
		}
	}
	if u.line {
		out.Line = r.Line
	}
	return out
}

// tiersV2Of is the v2 shape of v; nil gives nil.
func tiersV2Of(v *tiersView) *tiersViewV2 {
	if v == nil {
		return nil
	}
	d, use := newDefs(), uses(v)
	out := &tiersViewV2{tiersView: *v, Tiers: make([]tierViewV2, len(v.Tiers))}
	for i, t := range v.Tiers {
		rows := make([]tierRowV2, len(t.Rows))
		for j, r := range t.Rows {
			rows[j] = d.row(r, use(t, r))
		}
		out.Tiers[i] = tierViewV2{tierView: t, Rows: rows}
	}
	out.BadgeDefs, out.FieldDefs = d.badges, d.fields
	return out
}

// pageV2 is the page of schema version 2: the viewModel with the two tier views in the v2 shape.
type pageV2 struct {
	viewModel
	ShortPutTiers    *tiersViewV2 `json:"short_put_tiers"`
	ShortPutTiersJPY *tiersViewV2 `json:"short_put_tiers_jpy,omitempty"`
	// Recaptures are the states of the manual re-capture requests (recapture.go); left out without any.
	Recaptures []RecaptureState `json:"recaptures,omitempty"`
	// ScanProgress is the open scan progress of each market with a plan (scanprogress.go); left out without any.
	ScanProgress []ScanProgress `json:"scan_progress,omitempty"`
}

// pageV2Of is vm as the page of schema version 2.
func pageV2Of(vm viewModel) pageV2 {
	vm.SchemaVersion = 2
	return pageV2{viewModel: vm, ShortPutTiers: tiersV2Of(vm.ShortPutTiers), ShortPutTiersJPY: tiersV2Of(vm.ShortPutTiersJPY)}
}
