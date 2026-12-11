package safety

import (
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/leads"
)

// WithCompanyDomain makes the guard refuse every send, of every action,
// from a mailbox at domain or a subdomain of it: cold outreach never comes
// from the company's own domain. domain is normalised, as config.Load does;
// empty refuses nothing.
func WithCompanyDomain(domain string) Option {
	return func(g *Guard) { g.companyDomain = domain }
}

// IsCompanyDomain reports whether address is at the company domain or a
// subdomain of it. It is false when no company domain is set and for
// anything that is not an email address.
func (g *Guard) IsCompanyDomain(address string) bool {
	_, domain, ok := strings.Cut(leads.NormalizeEmail(address), "@")
	return ok && g.companyDomain != "" && (domain == g.companyDomain || strings.HasSuffix(domain, "."+g.companyDomain))
}
