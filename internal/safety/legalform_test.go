package safety_test

import (
	"testing"
)

// nameCase is a business name and the reason a companies_only send to its
// role address at its own domain gets, "" when it is allowed.
type nameCase struct{ name, want string }

const refused = "country_mode"

// legalFormCases are, per country, names with one of its company forms as
// the last word, and near misses: no form, another country's form, the form
// inside a word, the form as an ordinary word, and the form written first.
var legalFormCases = []struct {
	country string
	cases   []nameCase
}{
	{"GB", []nameCase{
		{"Example Dental Ltd", ""},
		{"Example Dental Limited", ""},
		{"Example Dental PLC", ""},
		{"Example Dental LLP", ""},
		{"Example Dental ltd.", ""},
		{"Example Dental", refused},
		{"Example Dental AB", refused},
		{"Example Dental Unlimited", refused},
		{"Limited Edition Barbers", refused},
		{"Example Limited Partnership", refused},
	}},
	{"SE", []nameCase{
		{"Example Tandvård AB", ""},
		{"Example Tandvård ab,", ""},
		{"Example Tandvård", refused},
		{"Example Tandvård Oy", refused},
		{"Example Kebab", refused},
		{"AB Example Tandvård", refused},
	}},
	{"NO", []nameCase{
		{"Example Tannlege AS", ""},
		{"Example Tannlege ASA", ""},
		{"Example Tannlege", refused},
		{"Example Tannlege AB", refused},
		{"Example Atlas", refused},
		{"Fish As You Like", refused},
	}},
	{"FI", []nameCase{
		{"Example Hammaslääkäri Oy", ""},
		{"Example Hammaslääkäri Oyj", ""},
		{"Example Hammaslääkäri", refused},
		{"Example Hammaslääkäri AS", refused},
		{"Example Ahoy", refused},
		{"Oy Example Hammaslääkäri", refused},
	}},
	{"FR", []nameCase{
		{"Example Dentaire SAS", ""},
		{"Example Dentaire SASU", ""},
		{"Example Dentaire SARL", ""},
		{"Example Dentaire EURL", ""},
		{"Example Dentaire SA", ""},
		{"Example Dentaire", refused},
		{"Example Dentaire EI", refused},
		{"Example Dentaire Ltd", refused},
		{"Example Salsa", refused},
		{"Marie et sa fille", refused},
		{"SARL Example Dentaire", refused},
	}},
	{"HR", []nameCase{
		{"Example Stomatologija d.o.o.", ""},
		{"Example Stomatologija j.d.o.o.", ""},
		{"Example Stomatologija D.D.", ""},
		{"Example Stomatologija", refused},
		{"Example Stomatologija obrt", refused},
		{"Example Stomatologija SA", refused},
		{"Example Studiod.o.o.", refused},
		{"d.o.o. Example Stomatologija", refused},
	}},
}

func TestCompaniesOnlyRequiresLegalForm(t *testing.T) {
	for _, country := range legalFormCases {
		for _, c := range country.cases {
			t.Run(country.country+"/"+c.name, func(t *testing.T) {
				e := newEnv(t)
				e.companiesOnly(t, country.country)
				l := e.lead(t, c.name, "example.com", country.country)

				checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", to)), c.want)
			})
		}
	}
}

func TestCompaniesOnlySendsNothingInACountryWithoutLegalForms(t *testing.T) {
	e := newEnv(t)
	e.companiesOnly(t, "DE")
	l := e.lead(t, "Example Dental Ltd", "example.com", "DE")

	d := e.authorize(t, e.send(t, l, "email", "first_contact", to))

	checkReason(t, d, refused)
	checkBlocked(t, e, l.ID, refused)
}

// companiesOnly sets country's email mode to companies_only.
func (e env) companiesOnly(t *testing.T, country string) {
	t.Helper()
	if err := e.settings.SetCountryEmailMode(t.Context(), country, "companies_only", "test rule"); err != nil {
		t.Fatalf("setting %s to companies_only: %v", country, err)
	}
}
