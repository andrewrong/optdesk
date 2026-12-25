package thirteenfpg

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

type viewStore struct{ db database }

var _ thirteenf.ViewReader = (*viewStore)(nil)

// The reads name every CIK at once. holding rows come by filing and then in filed order.
const (
	selectViewFilings = `SELECT ` + filingColumns + `, managers FROM rd.master_filing_r1 ` +
		`WHERE cik = ANY($1) AND period >= $2 ORDER BY cik, period, accepted_at, accession`
	selectViewHoldings = `SELECT cik, accession, ` + holdingColumns + ` FROM rd.master_holding_r1 ` +
		`WHERE cik = ANY($1) AND period >= $2 ORDER BY cik, accession, row_no`
)

// FilingsOf returns the whole documents of the CIKs from a period on, in two queries. A filing is written in one
// transaction and never changes, so the two need none: the rows of one saved between them are left out. A bad day is
// Permanent, a database error Retryable.
func (s *viewStore) FilingsOf(ctx context.Context, ciks []string, from contracts.Day) ([]thirteenf.Document, error) {
	day, err := time.Parse(time.DateOnly, string(from))
	if err != nil {
		return nil, permanent(fmt.Errorf("thirteenfpg: from day: %w", err))
	}
	asked := make([]string, 0, len(ciks))
	for _, c := range ciks {
		if c = normalCIK(c); c != "" {
			asked = append(asked, c)
		}
	}
	out := []thirteenf.Document{}
	if len(asked) == 0 {
		return out, nil
	}
	at := map[[2]string]int{} // the document of a (CIK, accession)
	err = s.db.Select(ctx, selectViewFilings, []any{asked, day}, func(sc scanner) error {
		doc, err := scanViewFiling(sc)
		at[[2]string{doc.Filing.CIK, doc.Filing.Accession}] = len(out)
		out = append(out, doc)
		return err
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("thirteenfpg: filings of many: %w", err))
	}
	err = s.db.Select(ctx, selectViewHoldings, []any{asked, day}, func(sc scanner) error {
		var cik, accession string
		h, err := scanHolding(sc, &cik, &accession)
		if i, ok := at[[2]string{cik, accession}]; ok {
			out[i].Holdings = append(out[i].Holdings, h)
		}
		return err
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("thirteenfpg: holdings of many: %w", err))
	}
	return out, nil
}

// scanViewFiling reads one row of rd.master_filing_r1: the cover and the managers.
func scanViewFiling(sc scanner) (thirteenf.Document, error) {
	var managers []byte
	f, err := scanFiling(sc, &managers)
	doc := thirteenf.Document{Filing: f}
	if err != nil {
		return doc, err
	}
	var list []struct {
		Seq        int    `json:"seq"`
		Name       string `json:"name"`
		CIK        string `json:"cik"`
		FileNumber string `json:"file_number"`
	}
	if err := json.Unmarshal(managers, &list); err != nil {
		return doc, fmt.Errorf("managers of %s: %w", f.Accession, err)
	}
	for _, m := range list {
		doc.Managers = append(doc.Managers, thirteenf.Manager(m))
	}
	return doc, nil
}

// Close releases the connections.
func (s *viewStore) Close() error { return s.db.Close() }

// OpenViews connects to the database named by dsn (the line of the page role ot_ro_pages, passed in by the caller).
func OpenViews(ctx context.Context, dsn string) (thirteenf.ViewReader, error) {
	pool, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &viewStore{db: pgDB{pool: pool}}, nil
}
