package leads

import "strings"

// IsFreeMail reports whether domain belongs to a public mailbox provider.
// Unrelated people and businesses share these domains, so they never merge
// leads and are never suppressed as a whole domain.
func IsFreeMail(domain string) bool {
	switch strings.ToLower(domain) {
	case "gmail.com", "googlemail.com",
		"outlook.com", "hotmail.com", "live.com", "msn.com", "passport.com",
		"yahoo.com", "ymail.com", "rocketmail.com",
		"icloud.com", "me.com", "mac.com",
		"aol.com", "aim.com",
		"proton.me", "protonmail.com", "protonmail.ch", "pm.me",
		"gmx.com", "gmx.net", "mail.com",
		"zoho.com", "zohomail.com",
		"yandex.com", "yandex.ru", "ya.ru", "mail.ru",
		"tutanota.com", "tutanota.de", "tuta.io", "tuta.com",
		"fastmail.com", "hey.com", "hushmail.com",
		"web.de", "t-online.de", "freenet.de",
		"orange.fr", "free.fr", "laposte.net", "sfr.fr",
		"libero.it", "virgilio.it",
		"qq.com", "163.com", "126.com", "naver.com", "daum.net", "rediffmail.com",

		// Country variants.
		"yahoo.co.uk", "yahoo.co.in", "yahoo.co.jp", "yahoo.co.nz", "yahoo.co.id",
		"yahoo.com.au", "yahoo.com.br", "yahoo.com.mx", "yahoo.com.ar", "yahoo.com.sg", "yahoo.com.ph",
		"yahoo.ca", "yahoo.fr", "yahoo.de", "yahoo.es", "yahoo.it", "yahoo.ie", "yahoo.in", "yahoo.se", "yahoo.gr",
		"outlook.co.uk", "outlook.fr", "outlook.de", "outlook.es", "outlook.it", "outlook.ie", "outlook.be",
		"outlook.at", "outlook.dk", "outlook.pt", "outlook.jp", "outlook.in", "outlook.sg", "outlook.co.nz",
		"outlook.com.au", "outlook.com.br", "outlook.com.ar", "outlook.com.tr",
		"hotmail.co.uk", "hotmail.fr", "hotmail.de", "hotmail.es", "hotmail.it", "hotmail.be", "hotmail.nl",
		"hotmail.se", "hotmail.ca", "hotmail.co.jp", "hotmail.co.nz", "hotmail.co.za",
		"hotmail.com.au", "hotmail.com.br", "hotmail.com.ar",
		"live.co.uk", "live.fr", "live.de", "live.it", "live.nl", "live.be", "live.ca", "live.com.au",
		"gmx.de", "gmx.at", "gmx.ch", "gmx.fr", "gmx.es", "gmx.co.uk", "gmx.us":
		return true
	}
	return false
}

// sharedPlatform reports whether host serves many businesses, each told apart
// by the path, not the host. Like free-mail domains, these never merge leads.
func sharedPlatform(host string) bool {
	switch host {
	case "facebook.com", "m.facebook.com", "fb.com", "instagram.com", "linkedin.com", "x.com", "twitter.com",
		"tiktok.com", "youtube.com", "linktr.ee", "sites.google.com", "maps.google.com", "g.page", "goo.gl",
		"maps.app.goo.gl", "yelp.com", "tripadvisor.com", "wa.me":
		return true
	}
	return false
}
