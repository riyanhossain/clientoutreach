package message_test

import (
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

const leadWebsite = "https://www.example.com"

func profile() settings.OwnerProfile {
	return settings.OwnerProfile{
		Name:       "Alex Example",
		BookingURL: "https://cal.example.org/alex",
		Portfolio: []settings.PortfolioItem{
			{Title: "Clinic site", URL: "https://www.work.example.net/clinic"},
		},
		PriceRanges: []settings.PriceRange{
			{Service: "Website", From: 1500, To: 4000, Currency: "USD"},
		},
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string // a fragment of the one expected problem; "" means none
	}{
		{"clean body", "Hi, your booking page at https://example.com/book takes 9 seconds to load on a " +
			"phone. I fix that for $1,500. Book a call: https://cal.example.org/alex.", ""},
		{"exactly 2,000 characters", strings.Repeat("é", 2000), ""},
		{"empty body", "", "empty"},
		{"blank body", " \n\t", "empty"},
		{"over 2,000 characters", strings.Repeat("é", 2001), "2,000 characters"},
		{"HTML tag", "Hi <b>there</b>.", "HTML"},
		{"HTML link", `See <a href="https://example.com">your site</a>.`, "HTML"},
		{"URL on another host", "See https://other.example.net/x for more.", "other.example.net"},
		{"email address", "Write to info@example.com any time.", "email address"},
		{"bracket placeholder", "Hi [Name], quick note.", "[Name]"},
		{"brace placeholder", "Hello {{company}} team.", "{{company}}"},
		{"angle placeholder", "I noticed <insert observation> on your site.", "<insert observation>"},
		{"price not in profile", "It would cost $999.", "$999"},
		{"opt-out line", "Thanks. " + message.OptOutLine, "opt-out"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := message.Validate(tt.body, profile(), leadWebsite)
			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("Validate = %q, want no problems", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], tt.want) {
				t.Errorf("Validate = %q, want one problem mentioning %q", got, tt.want)
			}
		})
	}
}

func TestValidateAllowsOwnAndLeadURLsOnly(t *testing.T) {
	tests := []struct {
		url     string
		allowed bool
	}{
		{"https://cal.example.org/alex", true},              // booking
		{"https://work.example.net/clinic", true},           // portfolio, listed with www.
		{"https://www.example.com/contact", true},           // the lead's site
		{"http://EXAMPLE.com", true},                        // scheme and case do not matter
		{"www.example.com/menu", true},                      // no scheme
		{"https://example.org", false},                      // a parent of the booking host
		{"https://example.com.attacker.example.net", false}, // look-alike
		{"www.other.example.net", false},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			got := message.Validate("Have a look: "+tt.url+" thanks.", profile(), leadWebsite)
			if allowed := len(got) == 0; allowed != tt.allowed {
				t.Errorf("Validate = %q, want allowed %v", got, tt.allowed)
			}
		})
	}
}

func TestValidateFlagsBareDomainNotInProfile(t *testing.T) {
	tests := []struct{ body, domain string }{
		{"Have a look at example.org when you can.", "example.org"}, // a parent of the booking host
		{"We built shop.example.co.uk last year.", "shop.example.co.uk"},
		{"Compare example.net/pricing, thanks.", "example.net/pricing"},
		{"See other.example.net.", "other.example.net"},
		{"Visit EXAMPLE.ORG today.", "EXAMPLE.ORG"},
		{"Ours is at (studio.example.io).", "studio.example.io"},
	}
	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			got := message.Validate(tt.body, profile(), leadWebsite)
			want := "body links to " + tt.domain + ", which is not the booking link"
			if len(got) != 1 || !strings.HasPrefix(got[0], want) {
				t.Errorf("Validate = %q, want one problem starting %q", got, want)
			}
		})
	}
}

func TestValidateAllowsBareDomainOfLeadOrProfile(t *testing.T) {
	tests := []string{
		"I loaded example.com on my phone.",         // the lead's site
		"Example.com/menu takes 9 seconds to load.", // case does not matter
		"Book a call at cal.example.org/alex.",      // booking
		"My work is at work.example.net/clinic.",    // portfolio, listed with www.
	}
	for _, body := range tests {
		t.Run(body, func(t *testing.T) {
			if got := message.Validate(body, profile(), leadWebsite); len(got) != 0 {
				t.Errorf("Validate = %q, want no problems", got)
			}
		})
	}
}

func TestValidateIgnoresDotsThatAreNotDomains(t *testing.T) {
	tests := []struct{ name, body string }{
		{"technology name", "I rebuilt it in Node.js last spring."},
		{"e.g.", "Small fixes, e.g. faster images."},
		{"i.e.", "The menu, i.e. the first page, is slow."},
		{"etc.", "Images, fonts, etc. all load late."},
		{"version number", "Your theme is still on v1.2 of the plugin."},
		{"decimal", "It takes 9.5 seconds to load."},
		{"PDF file name", "The menu is a report.pdf download."},
		{"HTML file name", "Only index.html loads on a phone."},
		{"email address", "Write to info@example.co.uk any time."},
		{"sentence with no space after the full stop", "It loads slowly.It also shifts."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, problem := range message.Validate(tt.body, profile(), leadWebsite) {
				if strings.Contains(problem, "links to") {
					t.Errorf("Validate = %q, want no link problem", problem)
				}
			}
		})
	}
}

func TestValidateAllowsPricesFromProfileOnly(t *testing.T) {
	tests := []struct {
		body    string
		allowed bool
	}{
		{"It starts at $1,500.", true},
		{"Most land near $4,000.00 in total.", true},
		{"From USD 1500 to 4000 USD.", true},
		{"Usually about $4k.", true},
		{"It would cost $999.", false},
		{"It would cost €2,000.", false},
		{"Roughly 2500 AUD.", false},
		{"Two pages, 9 seconds, 3 fixes.", true}, // numbers that are not money
	}
	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			got := message.Validate(tt.body, profile(), leadWebsite)
			if allowed := len(got) == 0; allowed != tt.allowed {
				t.Errorf("Validate = %q, want allowed %v", got, tt.allowed)
			}
		})
	}
}

func TestWordCount(t *testing.T) {
	tests := []struct {
		s    string
		want int
	}{
		{"", 0},
		{" \n ", 0},
		{"Hello there.", 2},
		{"One  two\nthree\tfour — five", 6},
	}
	for _, tt := range tests {
		if got := message.WordCount(tt.s); got != tt.want {
			t.Errorf("WordCount(%q) = %d, want %d", tt.s, got, tt.want)
		}
	}
}
