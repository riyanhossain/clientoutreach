package mailcheck

import (
	"context"
	"fmt"
	"strings"
)

// A blocklist's answer for the server's address. Only Listed may pause a
// mailbox; Unknown is shown and pauses nothing.
const (
	Listed  = "listed"
	Clean   = "clean"
	Unknown = "unknown"
)

// listedAnswer is what each list in Blocklists returns for a listed address.
// Anything else, such as a refused query's 127.255.255.x, is not a listing.
const listedAnswer = "127.0.0.2"

// Listing is one list's answer. Detail says why when Status is Unknown.
type Listing struct {
	List   string // the list's DNS zone
	Status string
	Detail string
}

// Blocklists looks ipv4 up on each public blocklist whose current terms allow
// free use like this one, with no key and no registration (checked for
// CO-050: SpamCop, PSBL, UCEPROTECT level 1). Spamhaus is left out because
// its free mirror is for non-commercial use only, and Barracuda because it
// needs registration. A timeout, an error or an unexpected answer is
// Unknown, never Listed.
func (c *Checker) Blocklists(ctx context.Context, ipv4 string) ([]Listing, error) {
	ip, err := parseIPv4(ipv4)
	if err != nil {
		return nil, err
	}
	ctx, cancel, r := c.start(ctx)
	defer cancel()
	o := ip.As4()
	reversed := fmt.Sprintf("%d.%d.%d.%d", o[3], o[2], o[1], o[0])
	var out []Listing
	for _, list := range []string{"bl.spamcop.net", "psbl.surriel.com", "dnsbl-1.uceprotect.net"} {
		addrs, err := r.LookupHost(ctx, reversed+"."+list)
		out = append(out, listing(list, addrs, err))
	}
	return out, nil
}

func listing(list string, addrs []string, err error) Listing {
	switch {
	case notFound(err):
		return Listing{List: list, Status: Clean}
	case err != nil:
		return Listing{List: list, Status: Unknown, Detail: describe(err)}
	}
	for _, a := range addrs {
		if a != listedAnswer {
			return Listing{List: list, Status: Unknown,
				Detail: "the list answered " + strings.Join(addrs, ", ") + ", which is not a listing; it may have refused the query"}
		}
	}
	return Listing{List: list, Status: Listed, Detail: "the list answered " + listedAnswer}
}
