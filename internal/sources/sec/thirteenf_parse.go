package sec

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

// The struct tags carry no namespace, so encoding/xml matches by local name: the default namespace and a
// prefix such as ns1: read the same.

// The cover holds no field of signatureBlock or contactInfo: personal data is not read.
type xmlPrimary struct {
	XMLName        xml.Name `xml:"edgarSubmission"`
	SubmissionType string   `xml:"headerData>submissionType"`
	Period         string   `xml:"headerData>filerInfo>periodOfReport"`
	IsAmendment    string   `xml:"formData>coverPage>isAmendment"`
	AmendmentNo    string   `xml:"formData>coverPage>amendmentNo"`
	AmendmentType  string   `xml:"formData>coverPage>amendmentInfo>amendmentType"`
	ReportType     string   `xml:"formData>coverPage>reportType"`
	ManagerName    string   `xml:"formData>coverPage>filingManager>name"`
	EntryTotal     string   `xml:"formData>summaryPage>tableEntryTotal"`
	ValueTotal     string   `xml:"formData>summaryPage>tableValueTotal"`
	Managers       []struct {
		Seq        string `xml:"sequenceNumber"`
		Name       string `xml:"otherManager>name"`
		CIK        string `xml:"otherManager>cik"`
		FileNumber string `xml:"otherManager>form13FFileNumber"`
	} `xml:"formData>summaryPage>otherManagers2Info>otherManager2"`
}

type xmlTable struct {
	XMLName xml.Name  `xml:"informationTable"`
	Rows    []xmlInfo `xml:"infoTable"`
}

type xmlInfo struct {
	Issuer     string `xml:"nameOfIssuer"`
	Class      string `xml:"titleOfClass"`
	CUSIP      string `xml:"cusip"`
	Value      string `xml:"value"`
	Amount     string `xml:"shrsOrPrnAmt>sshPrnamt"`
	AmountType string `xml:"shrsOrPrnAmt>sshPrnamtType"`
	PutCall    string `xml:"putCall"`
	Discretion string `xml:"investmentDiscretion"`
	Managers   string `xml:"otherManager"`
	Sole       string `xml:"votingAuthority>Sole"`
	Shared     string `xml:"votingAuthority>Shared"`
	None       string `xml:"votingAuthority>None"`
}

// valueUnit is the number of dollars in one unit of the values of a filing. A filing filed before
// 2023-01-03 states thousands, whatever its period. The year in the accession number settles the filing
// day, except for a 2022 number accepted after 17:30 on 2022-12-30, which is filed on 2023-01-03: the
// time of the folder listing tells that one. accession is already checked by accessionRE.
func valueUnit(accession, modified string) int64 {
	switch year := accession[11:13]; {
	case year == "22" && modified >= "2022-12-30 17:30" && modified < "2023-01-04":
		return 1
	case year <= "22" || year >= "93": // 93 to 99 are the 1990s.
		return 1000
	}
	return 1
}

// parseError names what is wrong without any text of the document.
func parseError(what string) error { return fail(contracts.Permanent, "sec: 13F %s", what) }

// number reads a required whole number.
func number(s, field string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, parseError(field + " is not a whole number")
	}
	return n, nil
}

// parseCover reads primary_doc.xml. A notice has no summary page, so the totals may be absent.
func parseCover(body []byte) (sources.ThirteenFCover, error) {
	var none sources.ThirteenFCover
	var in xmlPrimary
	if err := xml.Unmarshal(body, &in); err != nil {
		return none, parseError("primary document is not the expected XML")
	}
	period, err := time.Parse("01-02-2006", strings.TrimSpace(in.Period))
	if err != nil {
		return none, parseError("periodOfReport is not MM-DD-YYYY")
	}
	cover := sources.ThirteenFCover{
		SubmissionType: strings.TrimSpace(in.SubmissionType),
		Period:         contracts.Day(period.Format(time.DateOnly)),
		AmendmentType:  strings.TrimSpace(in.AmendmentType),
		ReportType:     strings.TrimSpace(in.ReportType),
		ManagerName:    strings.TrimSpace(in.ManagerName),
	}
	if cover.SubmissionType == "" {
		return none, parseError("primary document has no submissionType")
	}
	switch cover.AmendmentType {
	case "", "NEW HOLDINGS", "RESTATEMENT":
	default:
		return none, parseError("amendmentType is unknown")
	}
	if s := strings.TrimSpace(in.IsAmendment); s != "" {
		if cover.IsAmendment, err = strconv.ParseBool(s); err != nil {
			return none, parseError("isAmendment is not a boolean")
		}
	}
	var amendmentNo, entries int64
	for _, f := range []struct {
		to    *int64
		text  string
		field string
	}{
		{&amendmentNo, in.AmendmentNo, "amendmentNo"},
		{&entries, in.EntryTotal, "tableEntryTotal"},
		{&cover.TableValueTotal, in.ValueTotal, "tableValueTotal"},
	} {
		if strings.TrimSpace(f.text) == "" {
			continue
		}
		if *f.to, err = number(f.text, f.field); err != nil {
			return none, err
		}
	}
	cover.AmendmentNo, cover.TableEntryTotal = int(amendmentNo), int(entries)
	for _, m := range in.Managers {
		seq, err := number(m.Seq, "sequenceNumber")
		if err != nil {
			return none, err
		}
		cover.OtherManagers = append(cover.OtherManagers, sources.ThirteenFManager{
			Seq:        int(seq),
			Name:       strings.TrimSpace(m.Name),
			CIK:        strings.TrimSpace(m.CIK),
			FileNumber: strings.TrimSpace(m.FileNumber),
		})
	}
	return cover, nil
}

// maxDroppedRunes bounds the text of the filing that a note repeats.
const maxDroppedRunes = 40

// parseTable reads the holding rows. note says what was dropped from them and is empty when nothing was.
func parseTable(body []byte) (rows []sources.ThirteenFRow, note string, err error) {
	var table xmlTable
	if err := xml.Unmarshal(body, &table); err != nil {
		return nil, "", parseError("information table is not the expected XML")
	}
	rows = make([]sources.ThirteenFRow, 0, len(table.Rows))
	var texts []string // distinct dropped texts, in the order of the rows
	affected := 0
	for _, in := range table.Rows {
		row, dropped, err := parseRow(in)
		if err != nil {
			return nil, "", err
		}
		rows = append(rows, row)
		if dropped == "" {
			continue
		}
		affected++
		if !slices.Contains(texts, dropped) {
			texts = append(texts, dropped)
		}
	}
	if affected > 0 {
		text := []rune(strings.Join(texts, ", "))
		note = fmt.Sprintf("otherManager: dropped %q in %d rows", string(text[:min(len(text), maxDroppedRunes)]), affected)
	}
	return rows, note, nil
}

// parseOtherManagers reads the sequence numbers of the other managers, which filers separate in several ways.
// A part that is no positive whole number of 32 bits (the width the store holds) is returned in dropped: it does not affect the holding.
func parseOtherManagers(text string) (seqs []int, dropped string) {
	var bad []string
	for _, part := range strings.FieldsFunc(text, isManagerSeparator) {
		if n, err := strconv.ParseInt(part, 10, 32); err == nil && n > 0 {
			seqs = append(seqs, int(n))
		} else {
			bad = append(bad, part)
		}
	}
	return seqs, strings.Join(bad, " ")
}

func isManagerSeparator(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }

func parseRow(in xmlInfo) (row sources.ThirteenFRow, dropped string, err error) {
	row = sources.ThirteenFRow{
		Issuer:     strings.TrimSpace(in.Issuer),
		Class:      strings.TrimSpace(in.Class),
		CUSIP:      strings.TrimSpace(in.CUSIP),
		AmountType: strings.TrimSpace(in.AmountType),
		Discretion: strings.TrimSpace(in.Discretion),
		PutCall:    strings.TrimSpace(in.PutCall),
	}
	if row.CUSIP == "" {
		return row, "", parseError("row has no cusip")
	}
	if row.AmountType != "SH" && row.AmountType != "PRN" {
		return row, "", parseError("sshPrnamtType is neither SH nor PRN")
	}
	if row.PutCall != "" && row.PutCall != "Put" && row.PutCall != "Call" {
		return row, "", parseError("putCall is neither Put nor Call")
	}
	for _, f := range []struct {
		to    *int64
		text  string
		field string
	}{
		{&row.ValueUSD, in.Value, "value"},
		{&row.Amount, in.Amount, "sshPrnamt"},
		{&row.VotingSole, in.Sole, "votingAuthority Sole"},
		{&row.VotingShared, in.Shared, "votingAuthority Shared"},
		{&row.VotingNone, in.None, "votingAuthority None"},
	} {
		n, err := number(f.text, f.field)
		if err != nil {
			return row, "", err
		}
		*f.to = n
	}
	row.OtherManagers, dropped = parseOtherManagers(in.Managers)
	return row, dropped, nil
}
