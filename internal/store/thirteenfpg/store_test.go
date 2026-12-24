package thirteenfpg

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

const (
	tFiling  = "masters.filing"
	tManager = "masters.filing_manager"
	tHolding = "masters.holding"
)

// fakeDB is an in-memory database seam: the argument lists of the inserted rows by table. A transaction keeps its
// rows only when it commits.
type fakeDB struct {
	tables  map[string][][]any
	txs     int
	selects int
	failAt  int // the failAt-th Exec of a transaction fails with failErr; 0 never fails
	failErr error
}

type fakeTx struct {
	db      *fakeDB
	n       int
	pending map[string][][]any
}

// tableOf returns the table a statement names.
func tableOf(sql string) string {
	for _, t := range []string{tManager, tFiling, tHolding} {
		if strings.Contains(sql, " "+t+" ") {
			return t
		}
	}
	return ""
}

func (t *fakeTx) Exec(_ context.Context, sql string, args ...any) (int64, error) {
	t.n++
	if t.n == t.db.failAt {
		return 0, t.db.failErr
	}
	table := tableOf(sql)
	if table == tFiling {
		for _, r := range t.db.tables[tFiling] {
			if r[0] == args[0] && r[1] == args[1] {
				return 0, nil
			}
		}
	}
	t.pending[table] = append(t.pending[table], args)
	return 1, nil
}

func (f *fakeDB) InTx(_ context.Context, fn func(execer) error) error {
	f.txs++
	tx := &fakeTx{db: f, pending: map[string][][]any{}}
	if err := fn(tx); err != nil {
		return err
	}
	for t, rows := range tx.pending {
		f.tables[t] = append(f.tables[t], rows...)
	}
	return nil
}

// Select gives the rows of one CIK (args[0]): of one accession when args[1] is text, from a period when it is a
// time. A child table gives the columns after its key, as the query lists them.
func (f *fakeDB) Select(_ context.Context, sql string, args []any, scan func(scanner) error) error {
	f.selects++
	table := tableOf(sql)
	skip := map[string]int{tFiling: 0, tManager: 2, tHolding: 3}[table]
	for _, r := range f.tables[table] {
		if r[0] != args[0] {
			continue
		}
		if from, ok := args[1].(time.Time); ok {
			if r[3].(time.Time).Before(from) {
				continue
			}
		} else if r[1] != args[1] {
			continue
		}
		if err := scan(fakeRow(r[skip:])); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeDB) Close() error { return nil }

// fakeRow copies stored values into the destinations of a scan; the types must be those of the insert.
type fakeRow []any

func (r fakeRow) Scan(dest ...any) error {
	for i, d := range dest {
		reflect.ValueOf(d).Elem().Set(reflect.ValueOf(r[i]))
	}
	return nil
}

func newFake() (*filingStore, *fakeDB) {
	db := &fakeDB{tables: map[string][][]any{}}
	return &filingStore{db: db}, db
}

func sample() thirteenf.Document {
	return thirteenf.Document{
		Filing: thirteenf.Filing{CIK: "1067983", Accession: "0001193125-26-463399", Form: "13F-HR",
			Period: "2026-09-30", FilingDate: "2026-11-14", AcceptedAt: time.Date(2026, 11, 14, 21, 0, 0, 0, time.UTC),
			ReportType: "13F HOLDINGS REPORT", ManagerName: "Example Manager", TableEntryTotal: 2,
			TableValueTotal: 300, FetchedAt: time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC)},
		Managers: []thirteenf.Manager{{Seq: 1, Name: "Only A Name"}, {Seq: 2, CIK: "0000000002", FileNumber: "28-2"}},
		Holdings: []thirteenf.Holding{
			{Issuer: "ACME", Class: "COM", CUSIP: "000000001", ValueUSD: 100, Amount: 10, AmountType: "SH",
				Discretion: "DFND", OtherManagers: []int{1, 2}, VotingSole: 10},
			{Issuer: "ACME", Class: "COM", CUSIP: "000000001", ValueUSD: 200, Amount: 20, AmountType: "PRN",
				PutCall: "Put", Discretion: "SOLE", VotingNone: 20},
		},
	}
}

// covers: A1
func TestSaveFilingWritesAllInOneTx(t *testing.T) {
	t.Parallel()
	st, db := newFake()
	saved, err := st.SaveFiling(context.Background(), sample())
	if err != nil || !saved {
		t.Fatalf("saved=%v err=%v, want true, nil", saved, err)
	}
	if db.txs != 1 {
		t.Errorf("transactions = %d, want 1", db.txs)
	}
	for table, want := range map[string]int{tFiling: 1, tManager: 2, tHolding: 2} {
		if got := len(db.tables[table]); got != want {
			t.Fatalf("%s holds %d rows, want %d", table, got, want)
		}
	}
	// cik, accession, row_no: the row number is the order in the filing.
	for i, r := range db.tables[tHolding] {
		if want := []any{"1067983", "0001193125-26-463399", i + 1}; !slices.Equal(r[:3], want) {
			t.Errorf("holding %d key = %v, want %v", i, r[:3], want)
		}
	}
}

// covers: A2
func TestSaveFilingRollsBackAndClassifiesErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want contracts.ErrorKind
	}{
		{"constraint", &pgconn.PgError{Code: "23514"}, contracts.Permanent},
		{"other database error", &pgconn.PgError{Code: "57P01"}, contracts.Retryable},
		{"connection", errors.New("connection reset"), contracts.Retryable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st, db := newFake()
			db.failAt, db.failErr = 5, c.err // the second holding row
			saved, err := st.SaveFiling(context.Background(), sample())
			var te contracts.TypedError
			if saved || !errors.As(err, &te) || te.Kind() != c.want || !errors.Is(err, c.err) {
				t.Fatalf("saved=%v err=%v, want false and a %v error wrapping the cause", saved, err, c.want)
			}
			if len(db.tables) != 0 {
				t.Errorf("rows kept after the failure: %v", db.tables)
			}
		})
	}
}

// covers: A3
func TestSaveFilingRejectsMissingKey(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(*thirteenf.Filing){
		"no cik":        func(f *thirteenf.Filing) { f.CIK = "" },
		"cik of zeros":  func(f *thirteenf.Filing) { f.CIK = "0000" },
		"no accession":  func(f *thirteenf.Filing) { f.Accession = "" },
		"no period":     func(f *thirteenf.Filing) { f.Period = "" },
		"bad period":    func(f *thirteenf.Filing) { f.Period = "30-09-2026" },
		"no filing day": func(f *thirteenf.Filing) { f.FilingDate = "" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, db := newFake()
			doc := sample()
			edit(&doc.Filing)
			saved, err := st.SaveFiling(context.Background(), doc)
			var te contracts.TypedError
			if saved || !errors.As(err, &te) || te.Kind() != contracts.Permanent {
				t.Fatalf("saved=%v err=%v, want false and Permanent", saved, err)
			}
			if db.txs != 0 {
				t.Errorf("transactions = %d, want none", db.txs)
			}
		})
	}
}

// covers: A4
func TestCIKLeadingZerosNormalized(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, _ := newFake()
	doc := sample()
	doc.Filing.CIK = "0001067983"
	if saved, err := st.SaveFiling(ctx, doc); err != nil || !saved {
		t.Fatalf("save: %v, %v", saved, err)
	}
	// The same filing with the other writing of the CIK is the same filing.
	if saved, err := st.SaveFiling(ctx, sample()); err != nil || saved {
		t.Fatalf("second save: %v, %v, want false, nil", saved, err)
	}
	for _, cik := range []string{"1067983", "0001067983", "001067983"} {
		list, err := st.Filings(ctx, cik, "2026-09-30")
		if err != nil || len(list) != 1 || list[0].CIK != "1067983" {
			t.Fatalf("Filings(%q) = %+v, %v, want the one filing of 1067983", cik, list, err)
		}
		got, found, err := st.Filing(ctx, cik, doc.Filing.Accession)
		want := sample()
		if err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Fatalf("Filing(%q) = %+v, %v, %v, want %+v", cik, got, found, err, want)
		}
	}
}
