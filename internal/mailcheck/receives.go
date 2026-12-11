package mailcheck

import (
	"context"
	"fmt"
	"strings"
)

// Receives reports, from DNS alone, whether domain accepts mail: it has a
// usable MX record or, with no MX record at all, an address record, which is
// where SMTP delivers then (RFC 5321 §5.1). A null MX, the single record "."
// (RFC 7505), and a domain that does not exist are a definite no. A timeout
// or a server failure is an error: the answer is not known yet. Nothing
// connects to the domain's mail server.
func (c *Checker) Receives(ctx context.Context, domain string) (bool, error) {
	ctx, cancel, r := c.start(ctx)
	defer cancel()
	mxs, err := r.LookupMX(ctx, domain)
	for _, mx := range mxs {
		if strings.TrimSuffix(mx.Host, ".") != "" {
			return true, nil
		}
	}
	switch {
	case len(mxs) > 0:
		return false, nil
	case err != nil && !notFound(err):
		return false, fmt.Errorf("looking up the MX records of %s: %w", domain, err)
	}
	// Go reports a missing domain and a domain with no MX record alike, as
	// not found, so only the address lookup tells them apart.
	addrs, err := r.LookupHost(ctx, domain)
	if err != nil && !notFound(err) {
		return false, fmt.Errorf("looking up the address of %s: %w", domain, err)
	}
	return len(addrs) > 0, nil
}
