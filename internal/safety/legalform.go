package safety

import (
	"strings"
	"unicode"
)

// endsWithCompanyForm reports whether name ends with a legal form that, in
// country, only a company (a legal person) can carry, as "Example Dental Ltd"
// does in GB. Only the last word counts, ignoring case and trailing
// punctuation: an earlier word may be an ordinary one, as in "Limited Edition
// Barbers" or "Marie et sa fille", and UK and Norwegian law put the form at
// the end. A country without a list has no form that counts. Each list and
// its source is in docs/compliance/email-rules.md.
func endsWithCompanyForm(country, name string) bool {
	last := bareWord(name[strings.LastIndexFunc(name, unicode.IsSpace)+1:])
	for _, form := range companyForms(country) {
		if bareWord(form) == last {
			return true
		}
	}
	return false
}

// companyForms returns the legal forms only a company can carry in country.
// A form also open to sole traders, or whose status is unclear, is left out.
func companyForms(country string) []string {
	switch country {
	case "GB":
		return []string{"Ltd", "Limited", "PLC", "LLP"}
	case "SE":
		return []string{"AB"}
	case "NO":
		return []string{"AS", "ASA"}
	case "FI":
		return []string{"Oy", "Oyj"}
	case "FR":
		return []string{"SAS", "SASU", "SARL", "EURL", "SA"}
	case "HR":
		return []string{"d.o.o.", "j.d.o.o.", "d.d."}
	}
	return nil
}

// bareWord is w in lower case without trailing punctuation, so that "Ltd.",
// "LTD," and "ltd" compare equal.
func bareWord(w string) string {
	return strings.ToLower(strings.TrimRightFunc(w, unicode.IsPunct))
}
