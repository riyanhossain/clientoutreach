package settings

// seedCountries returns the 35 target markets from PRD §5.1 with their launch
// email modes: on for the USA, published business addresses only for Canada,
// Australia and New Zealand, and off for every European country until its
// rule has been checked.
func seedCountries() []Country {
	return []Country{
		{Code: "US", Name: "United States", Tier: 1, EmailMode: "on"},
		{Code: "CA", Name: "Canada", Tier: 1, EmailMode: "published_only"},
		{Code: "AU", Name: "Australia", Tier: 1, EmailMode: "published_only"},
		{Code: "NZ", Name: "New Zealand", Tier: 1, EmailMode: "published_only"},
		{Code: "GB", Name: "United Kingdom", Tier: 1, EmailMode: "off"},
		{Code: "IE", Name: "Ireland", Tier: 1, EmailMode: "off"},
		{Code: "NL", Name: "Netherlands", Tier: 1, EmailMode: "off"},
		{Code: "SE", Name: "Sweden", Tier: 1, EmailMode: "off"},
		{Code: "DK", Name: "Denmark", Tier: 1, EmailMode: "off"},
		{Code: "NO", Name: "Norway", Tier: 1, EmailMode: "off"},
		{Code: "FI", Name: "Finland", Tier: 1, EmailMode: "off"},
		{Code: "CH", Name: "Switzerland", Tier: 1, EmailMode: "off"},

		{Code: "DE", Name: "Germany", Tier: 2, EmailMode: "off"},
		{Code: "FR", Name: "France", Tier: 2, EmailMode: "off"},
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
		{Code: "HR", Name: "Croatia", Tier: 3, EmailMode: "off"},
		{Code: "SI", Name: "Slovenia", Tier: 3, EmailMode: "off"},
		{Code: "LT", Name: "Lithuania", Tier: 3, EmailMode: "off"},
		{Code: "LV", Name: "Latvia", Tier: 3, EmailMode: "off"},
		{Code: "EE", Name: "Estonia", Tier: 3, EmailMode: "off"},
		{Code: "CY", Name: "Cyprus", Tier: 3, EmailMode: "off"},
		{Code: "MT", Name: "Malta", Tier: 3, EmailMode: "off"},
		{Code: "IS", Name: "Iceland", Tier: 3, EmailMode: "off"},
	}
}
