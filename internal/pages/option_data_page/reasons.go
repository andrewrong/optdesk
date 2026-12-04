package option_data_page

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The reason codes of the field reasons the page lists.
const (
	codeFieldMissing    = "field_missing"
	codeFieldsComplete  = "fields_complete"
	codeNoConID         = "no_con_id"
	codeMissingContract = "missing_contract"
)

// reasonNotes returns the Detail, as stored, of each field reason of day whose subject is the page's symbol, in the
// order read; when there is none, the one note saying so. A nil reader or an empty symbol gives no note.
func reasonNotes(ctx context.Context, c Config, day contracts.Day) ([]string, error) {
	if c.Reasons == nil || c.Symbol == "" {
		return nil, nil
	}
	rs, err := c.Reasons.ReasonsOn(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("option_data_page: read reasons of %s: %w", day, err)
	}
	var notes []string
	for _, r := range rs {
		if shown(r.Code) && r.Subject == c.Symbol {
			notes = append(notes, r.Detail)
		}
	}
	if len(notes) == 0 {
		return []string{fmt.Sprintf("no field reasons recorded for %s", day)}, nil
	}
	return notes, nil
}

// shown is whether the page lists a reason with this code: the field reasons and the contract reasons.
func shown(code string) bool {
	switch code {
	case codeFieldMissing, codeFieldsComplete, codeNoConID, codeMissingContract:
		return true
	}
	return false
}

// pageNotes are the reason notes of day followed by Config.Notes, at most maxNotes.
func pageNotes(ctx context.Context, c Config, day contracts.Day) ([]string, error) {
	rn, err := reasonNotes(ctx, c, day)
	if err != nil {
		return nil, err
	}
	return append([]string{}, limit(append(rn, c.Notes...), maxNotes)...), nil
}
