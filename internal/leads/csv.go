package leads

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// maxImportRows is the most data rows one file may hold. A larger file is
	// refused before anything is stored.
	maxImportRows = 10000

	csvSource = "csv"

	// utf8BOM starts CSV files saved by Excel and Numbers.
	utf8BOM = "\xef\xbb\xbf"
)

// ImportResult says what ImportCSV did with each data row.
type ImportResult struct {
	Created, Merged, Skipped int
	Errors                   []RowError
}

// RowError is why the row starting at Line (1 is the header) was skipped, or
// why its address was left out of the lead it was imported as.
type RowError struct {
	Line    int
	Message string
}

func (r *ImportResult) skip(line int, msg string) {
	r.Skipped++
	r.Errors = append(r.Errors, RowError{Line: line, Message: msg})
}

// csvRow is one data row: its values by column, or why it could not be
// parsed.
type csvRow struct {
	line    int
	values  map[string]string
	problem string
}

// ImportCSV upserts one business lead per row of a CSV file with source
// "csv". The header row names the columns in any order and case: name
// (required), website, email, country, city and segment. Each row's
// source_ref is its normalised email; without one, its website's domain, or
// for a site on a shared platform the host and path ("facebook.com/joespizza"),
// since the bare domain would make every such row one lead.
// Rows that cannot be read or stored are skipped and listed in the result;
// the rest are imported. A row's address that no person reads (IsUnattended)
// is left out and listed; the row is skipped only when it has no website. A file without a name column or with more than
// 10,000 rows is refused whole. A database error stops the import, keeping
// the rows already stored, and returns the result so far.
func (s *Service) ImportCSV(ctx context.Context, r io.Reader) (ImportResult, error) {
	rows, err := readCSV(r)
	if err != nil {
		return ImportResult{}, fmt.Errorf("importing leads: %w", err)
	}
	var res ImportResult
	for _, row := range rows {
		if row.problem != "" {
			res.skip(row.line, row.problem)
			continue
		}
		n, dropped, err := row.newLead()
		created := false
		if err == nil {
			_, created, err = s.Upsert(ctx, n)
		}
		var invalid invalidError
		switch {
		case errors.As(err, &invalid):
			res.skip(row.line, invalid.msg)
		case err != nil:
			return res, fmt.Errorf("importing leads: line %d: %w", row.line, err)
		case created:
			res.Created++
		default:
			res.Merged++
		}
		if err == nil && dropped != "" {
			res.Errors = append(res.Errors, RowError{Line: row.line, Message: dropped})
		}
	}
	return res, nil
}

// readCSV returns the file's data rows in order.
func readCSV(r io.Reader) ([]csvRow, error) {
	cr := csv.NewReader(r)
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return nil, errors.New("the file is empty; it needs a header row")
	}
	if err != nil {
		return nil, fmt.Errorf("reading header: %w", err)
	}
	cols := map[string]int{}
	for i, h := range header {
		switch h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, utf8BOM))); h {
		case "name", "website", "email", "country", "city", "segment":
			cols[h] = i
		}
	}
	if _, ok := cols["name"]; !ok {
		return nil, errors.New("the header row has no name column")
	}

	var rows []csvRow
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if len(rows) == maxImportRows {
			return nil, fmt.Errorf("the file has more than %d rows", maxImportRows)
		}
		var parseErr *csv.ParseError
		if errors.As(err, &parseErr) {
			rows = append(rows, csvRow{line: parseErr.StartLine, problem: parseErr.Err.Error()})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("reading rows: %w", err)
		}
		line, _ := cr.FieldPos(0)
		values := map[string]string{}
		for c, i := range cols {
			values[c] = strings.TrimSpace(rec[i])
		}
		rows = append(rows, csvRow{line: line, values: values})
	}
}

// newLead builds the row's lead, and says why when it left out the row's
// address because no person reads it. Upsert checks the rest, so a bad email
// or website also comes back as an invalidError.
func (row csvRow) newLead() (NewLead, string, error) {
	v := row.values
	email, dropped := v["email"], ""
	if IsUnattended(email) {
		email = ""
		dropped = fmt.Sprintf("Imported without %s: no person reads that address.", NormalizeEmail(v["email"]))
		if v["website"] == "" {
			return NewLead{}, "", invalidf("%s is an address no person reads, and the row has no website",
				NormalizeEmail(v["email"]))
		}
	}
	if email == "" && v["website"] == "" {
		return NewLead{}, "", invalidf("a row needs an email or a website")
	}
	n := NewLead{
		Kind: kindBusiness, Name: v["name"], Website: v["website"],
		Country: v["country"], City: v["city"], Segment: v["segment"],
		Source: csvSource, SourceRef: SourceRef(email, v["website"]),
	}
	if email != "" {
		n.Identities = []Identity{{Channel: "email", Kind: identityEmail, Value: email}}
	}
	return n, dropped, nil
}

// SourceRef is the source_ref a lead added by hand or from a file is stored
// under: the normalised email when there is one, else websiteRef(website).
// It is "" when neither gives one.
func SourceRef(email, website string) string {
	if email != "" {
		return NormalizeEmail(email)
	}
	return websiteRef(website)
}

// websiteRef is a website's normalised domain, or on a shared platform its
// host and path in lower case, without scheme, query, fragment or trailing
// slash. It is "" for a website that is not a web address.
func websiteRef(website string) string {
	host := NormalizeDomain(website)
	if !sharedPlatform(host) {
		return host
	}
	u, _ := parseWebAddress(website)
	return host + strings.TrimRight(u.Path, "/")
}
