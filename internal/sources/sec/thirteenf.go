package sec

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

const (
	primaryDoc = "primary_doc.xml"
	acceptXML  = "application/xml, text/xml, */*"
)

var (
	cikRE       = regexp.MustCompile(`^[0-9]{1,10}$`)
	accessionRE = regexp.MustCompile(`^[0-9]{10}-[0-9]{2}-[0-9]{6}$`)
)

type thirteenF struct {
	*client
	archive string
}

var _ sources.NewThirteenFFunc = NewThirteenF

// NewThirteenF builds the 13F source. Every field of cfg is required. Its requests are paced at least
// 200 ms apart and share the timeout and the body limit of the other SEC client.
func NewThirteenF(cfg sources.ThirteenFConfig) (sources.ThirteenFSource, error) {
	if cfg.DataURL == "" || cfg.ArchiveURL == "" || cfg.UserAgent == "" || cfg.Clock == nil {
		return nil, fail(contracts.Permanent, "sec: DataURL, ArchiveURL, UserAgent and Clock are required")
	}
	return &thirteenF{
		client: &client{
			base:   strings.TrimRight(cfg.DataURL, "/"),
			agent:  cfg.UserAgent,
			clk:    cfg.Clock,
			pacer:  newPacer(cfg.Clock),
			client: &http.Client{Timeout: 60 * time.Second},
			sleep:  timerSleep,
		},
		archive: strings.TrimRight(cfg.ArchiveURL, "/"),
	}, nil
}

// ListFilings reads the submissions document of the CIK and every older page it names.
func (c *thirteenF) ListFilings(ctx context.Context, cik string) ([]sources.ThirteenFFiling, error) {
	if !cikRE.MatchString(cik) {
		return nil, fail(contracts.Permanent, "sec: bad CIK")
	}
	var main struct {
		Filings struct {
			Recent filingColumns `json:"recent"`
			Files  []struct {
				Name string `json:"name"`
			} `json:"files"`
		} `json:"filings"`
	}
	if err := c.getJSON(ctx, fmt.Sprintf("/submissions/CIK%010s.json", cik), &main); err != nil {
		return nil, err
	}
	out, err := main.Filings.Recent.thirteenF(nil)
	if err != nil {
		return nil, err
	}
	for _, file := range main.Filings.Files {
		var page filingColumns
		if err := c.getJSON(ctx, "/submissions/"+url.PathEscape(file.Name), &page); err != nil {
			return nil, err
		}
		if out, err = page.thirteenF(out); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(out, func(a, b sources.ThirteenFFiling) int {
		return cmp.Or(cmp.Compare(a.FilingDate, b.FilingDate), a.AcceptedAt.Compare(b.AcceptedAt))
	})
	return out, nil
}

// getJSON fetches one document of the data host and decodes it.
func (c *thirteenF) getJSON(ctx context.Context, path string, to any) error {
	doc, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(doc.body, to); err != nil {
		return fail(contracts.Permanent, "sec: submissions document is not the expected JSON")
	}
	return nil
}

// filingColumns is the columnar list of filings of a submissions document: row i is entry i of each.
type filingColumns struct {
	Accession []string `json:"accessionNumber"`
	Form      []string `json:"form"`
	Filed     []string `json:"filingDate"`
	Report    []string `json:"reportDate"`
	Accepted  []string `json:"acceptanceDateTime"`
}

// thirteenF appends the 13F rows of the columns to out.
func (f filingColumns) thirteenF(out []sources.ThirteenFFiling) ([]sources.ThirteenFFiling, error) {
	n := len(f.Accession)
	if len(f.Form) != n || len(f.Filed) != n || len(f.Report) != n || len(f.Accepted) != n {
		return nil, fail(contracts.Permanent, "sec: submissions columns differ in length")
	}
	for i, form := range f.Form {
		switch form {
		case "13F-HR", "13F-HR/A", "13F-NT", "13F-NT/A":
		default:
			continue
		}
		filing := sources.ThirteenFFiling{Accession: f.Accession[i], Form: form,
			Period: contracts.Day(f.Report[i]), FilingDate: contracts.Day(f.Filed[i])}
		if s := f.Accepted[i]; s != "" {
			at, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return nil, fail(contracts.Permanent, "sec: submissions acceptanceDateTime is not a time")
			}
			filing.AcceptedAt = at.UTC()
		}
		out = append(out, filing)
	}
	return out, nil
}

// FetchFiling reads index.json of the filing folder, then the cover and the information table.
func (c *thirteenF) FetchFiling(ctx context.Context, cik, accession string) (sources.ThirteenFDocument, error) {
	var none sources.ThirteenFDocument
	if !cikRE.MatchString(cik) || !accessionRE.MatchString(accession) {
		return none, fail(contracts.Permanent, "sec: bad CIK or accession number")
	}
	dir := fmt.Sprintf("%s/Archives/edgar/data/%s/%s/", c.archive, strings.TrimLeft(cik, "0"), strings.ReplaceAll(accession, "-", ""))
	table, modified, err := c.tableName(ctx, dir)
	if err != nil {
		return none, err
	}
	primary, err := c.getURL(ctx, dir+primaryDoc, acceptXML)
	if err != nil {
		return none, err
	}
	cover, err := parseCover(primary.body)
	if err != nil {
		return none, err
	}
	unit := valueUnit(accession, modified)
	cover.TableValueTotal *= unit
	out := sources.ThirteenFDocument{Cover: cover, FetchedAt: primary.at}
	if table == "" || strings.HasPrefix(cover.SubmissionType, "13F-NT") {
		return out, nil
	}
	doc, err := c.getURL(ctx, dir+url.PathEscape(table), acceptXML)
	if err != nil {
		return none, err
	}
	if out.Rows, out.Note, err = parseTable(doc.body); err != nil {
		return none, err
	}
	for i := range out.Rows {
		out.Rows[i].ValueUSD *= unit
	}
	out.FetchedAt = doc.at
	return out, nil
}

// tableName returns the name of the information table of the folder dir: its XML file other than the
// primary document. It is empty when the folder has none; the file name is the filer's own. modified is
// the time index.json gives for the primary document, in US Eastern time.
func (c *thirteenF) tableName(ctx context.Context, dir string) (table, modified string, err error) {
	index, err := c.getURL(ctx, dir+"index.json", "application/json")
	if err != nil {
		return "", "", err
	}
	var listing struct {
		Directory struct {
			Item []struct {
				Name     string `json:"name"`
				Modified string `json:"last-modified"`
			} `json:"item"`
		} `json:"directory"`
	}
	if err := json.Unmarshal(index.body, &listing); err != nil || len(listing.Directory.Item) == 0 {
		return "", "", fail(contracts.Permanent, "sec: index.json is not a filing folder listing")
	}
	for _, item := range listing.Directory.Item {
		if item.Name == primaryDoc {
			modified = item.Modified
		}
		if item.Name == primaryDoc || !strings.HasSuffix(strings.ToLower(item.Name), ".xml") {
			continue
		}
		if table != "" {
			return "", "", fail(contracts.Permanent, "sec: the filing folder has more than one information table")
		}
		table = item.Name
	}
	return table, modified, nil
}
