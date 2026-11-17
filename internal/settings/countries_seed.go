package settings

// TargetCountries returns the countries a bot may target: the ones every
// instance seeds, so the fleet can offer them and refuse an unknown code.
func TargetCountries() []Country { return seedCountries() }

// seedCountries returns the 35 target markets from PRD §5.1 with the email
// modes reviewed in docs/compliance/email-rules.md (CO-025). A mode other than
// off carries a note naming the rule and the document section it comes from.
func seedCountries() []Country {
	const doc = "docs/compliance/email-rules.md#"
	// companiesOnly is the note of a country whose law allows email to
	// companies but needs consent for sole traders. It stays off until the
	// owner switches it.
	companiesOnly := func(section string) string {
		return "Legal reading: companies_only (" + doc + section + "). Seeded off; the owner may switch it to " +
			"companies_only after reading that section. companies_only sends only to a role address at the " +
			"business's own domain, and only when the business's name ends with a company legal form listed " +
			"there. It works only in GB, SE, NO, FI, FR and HR; elsewhere it sends nothing."
	}
	return []Country{
		{Code: "US", Name: "United States", Tier: 1, EmailMode: "on",
			Note: "CAN-SPAM: opt-out, covers B2B; see " + doc + "united-states-us"},
		{Code: "CA", Name: "Canada", Tier: 1, EmailMode: "published_only",
			Note: "CASL s.10(9)(b): conspicuously published address, relevant message; see " + doc + "canada-ca"},
		{Code: "AU", Name: "Australia", Tier: 1, EmailMode: "published_only",
			Note: "Spam Act Sch 2 cl 4: conspicuously published address, relevant message; see " + doc + "australia-au"},
		{Code: "NZ", Name: "New Zealand", Tier: 1, EmailMode: "published_only",
			Note: "UEMA deemed consent: published in a business capacity, relevant message; see " + doc + "new-zealand-nz"},
		{Code: "GB", Name: "United Kingdom", Tier: 1, EmailMode: "off",
			Note: companiesOnly("united-kingdom-gb")},
		{Code: "IE", Name: "Ireland", Tier: 1, EmailMode: "on",
			Note: "S.I. 336/2011 reg 13(2), 13(4): business addresses, opt-out; see " + doc + "ireland-ie"},
		{Code: "NL", Name: "Netherlands", Tier: 1, EmailMode: "off"},
		{Code: "SE", Name: "Sweden", Tier: 1, EmailMode: "off",
			Note: companiesOnly("sweden-se")},
		{Code: "DK", Name: "Denmark", Tier: 1, EmailMode: "off"},
		{Code: "NO", Name: "Norway", Tier: 1, EmailMode: "off",
			Note: companiesOnly("norway-no")},
		{Code: "FI", Name: "Finland", Tier: 1, EmailMode: "off",
			Note: companiesOnly("finland-fi")},
		{Code: "CH", Name: "Switzerland", Tier: 1, EmailMode: "off"},

		{Code: "DE", Name: "Germany", Tier: 2, EmailMode: "off"},
		{Code: "FR", Name: "France", Tier: 2, EmailMode: "off",
			Note: companiesOnly("france-fr")},
		{Code: "IT", Name: "Italy", Tier: 2, EmailMode: "off"},
		{Code: "ES", Name: "Spain", Tier: 2, EmailMode: "off"},
		{Code: "BE", Name: "Belgium", Tier: 2, EmailMode: "off"},
		{Code: "AT", Name: "Austria", Tier: 2, EmailMode: "off"},
		{Code: "PL", Name: "Poland", Tier: 2, EmailMode: "off"},
		{Code: "PT", Name: "Portugal", Tier: 2, EmailMode: "off"},
		{Code: "LU", Name: "Luxembourg", Tier: 2, EmailMode: "off"},

		{Code: "CZ", Name: "Czechia", Tier: 3, EmailMode: "off"},
		{Code: "RO", Name: "Romania", Tier: 3, EmailMode: "off"},
		{Code: "GR", Name: "Greece", Tier: 3, EmailMode: "off"},
		{Code: "HU", Name: "Hungary", Tier: 3, EmailMode: "off"},
		{Code: "SK", Name: "Slovakia", Tier: 3, EmailMode: "off"},
		{Code: "BG", Name: "Bulgaria", Tier: 3, EmailMode: "off"},
		{Code: "HR", Name: "Croatia", Tier: 3, EmailMode: "off",
			Note: companiesOnly("croatia-hr")},
		{Code: "SI", Name: "Slovenia", Tier: 3, EmailMode: "off"},
		{Code: "LT", Name: "Lithuania", Tier: 3, EmailMode: "off"},
		{Code: "LV", Name: "Latvia", Tier: 3, EmailMode: "off"},
		{Code: "EE", Name: "Estonia", Tier: 3, EmailMode: "off"},
		{Code: "CY", Name: "Cyprus", Tier: 3, EmailMode: "off"},
		{Code: "MT", Name: "Malta", Tier: 3, EmailMode: "off"},
		{Code: "IS", Name: "Iceland", Tier: 3, EmailMode: "off"},
	}
}
