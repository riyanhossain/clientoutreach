package mailcheck

import (
	"context"
	"fmt"
)

// Sender reports whether domain publishes an SPF record and a DMARC record,
// for a mailbox at the owner's own domain that sends through a provider
// such as Google (architecture-r9 §8.1). It reads only that they exist, not
// what they allow: the provider's servers are not the owner's to check. A
// lookup that fails, as opposed to finding no record, is an error.
func (c *Checker) Sender(ctx context.Context, domain string) (spf, dmarc bool, err error) {
	ctx, cancel, r := c.start(ctx)
	defer cancel()
	recs, err := spfRecords(ctx, r, domain)
	if err != nil {
		return false, false, fmt.Errorf("looking up the SPF record for %s: %s", domain, describe(err))
	}
	txts, err := r.LookupTXT(ctx, "_dmarc."+domain)
	if err != nil && !notFound(err) {
		return false, false, fmt.Errorf("looking up the DMARC record for %s: %s", domain, describe(err))
	}
	for _, txt := range txts {
		dmarc = dmarc || tags(txt)["v"] == "DMARC1" // case sensitive (RFC 9989 §4.7)
	}
	return len(recs) > 0, dmarc, nil
}
