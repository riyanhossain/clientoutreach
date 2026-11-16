package web

import (
	"errors"
	"net/http"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// maxImportBytes is the largest CSV file the Leads screen accepts.
const maxImportBytes = 5 << 20

// formOverheadBytes is room for the multipart form around the file.
const formOverheadBytes = 64 << 10

type importView struct {
	Result leads.ImportResult
	Error  string
}

// importLeads imports an uploaded CSV file and shows what happened to each
// row.
func (s *Server) importLeads(w http.ResponseWriter, r *http.Request) {
	const tooBig = "The file is larger than 5 MB. Split it and import each part."
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes+formOverheadBytes)
	file, header, err := r.FormFile("file")
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxErr):
		s.render(w, r, "leads/import", importView{Error: tooBig})
		return
	case err != nil:
		s.render(w, r, "leads/import", importView{Error: "Choose a CSV file to import."})
		return
	}
	defer file.Close()
	if header.Size > maxImportBytes {
		s.render(w, r, "leads/import", importView{Error: tooBig})
		return
	}
	res, err := s.d.Leads.ImportCSV(r.Context(), file)
	v := importView{Result: res}
	if err != nil {
		// A file the import refuses whole (no name column, too many rows)
		// is the owner's to fix, so its reason is shown, with any rows
		// stored before the import stopped.
		v.Error = err.Error()
	}
	s.render(w, r, "leads/import", v)
}
