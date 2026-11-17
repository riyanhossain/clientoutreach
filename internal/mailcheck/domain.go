package mailcheck

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// The records Domain checks, in the order it reports them.
const (
	MX    = "MX"
	SPF   = "SPF"
	DKIM  = "DKIM"
	DMARC = "DMARC"
	PTR   = "PTR"
)

// Check is one record's outcome. Problem says in plain words what is wrong
// when OK is false.
type Check struct {
	Record  string
	OK      bool
	Problem string
}

// Result is a domain's preflight, one Check per record.
type Result struct {
	Checks []Check
}

// OK reports whether every record passed.
func (r Result) OK() bool {
	for _, c := range r.Checks {
		if !c.OK {
			return false
		}
	}
	return len(r.Checks) > 0
}

// Domain checks the DNS records a domain needs before a mailbox on the
// owner's server may send from it: MX, SPF authorising serverIPv4, DKIM at
// selector, DMARC, and a PTR for serverIPv4 naming serverHost that resolves
// back to it. A record that is wrong or cannot be read is a failed Check; the
// error is only for unusable arguments.
func (c *Checker) Domain(ctx context.Context, domain, selector, serverHost, serverIPv4 string) (Result, error) {
	ip, err := parseIPv4(serverIPv4)
	if err != nil {
		return Result{}, err
	}
	if domain == "" || selector == "" || serverHost == "" {
		return Result{}, errors.New("mailcheck: domain, selector and server host are required")
	}
	ctx, cancel, r := c.start(ctx)
	defer cancel()
	return Result{Checks: []Check{
		check(MX, checkMX(ctx, r, domain)),
		check(SPF, checkSPF(ctx, r, domain, ip)),
		check(DKIM, checkDKIM(ctx, r, selector+"._domainkey."+domain)),
		check(DMARC, checkDMARC(ctx, r, "_dmarc."+domain)),
		check(PTR, checkPTR(ctx, r, strings.TrimSuffix(serverHost, "."), ip)),
	}}, nil
}

func check(record, problem string) Check {
	return Check{Record: record, OK: problem == "", Problem: problem}
}

func checkMX(ctx context.Context, r Resolver, domain string) string {
	mxs, err := r.LookupMX(ctx, domain)
	if err != nil && !notFound(err) {
		return fmt.Sprintf("Could not look up the MX record for %s: %s.", domain, describe(err))
	}
	for _, mx := range mxs {
		if strings.TrimSuffix(mx.Host, ".") != "" {
			return ""
		}
	}
	return fmt.Sprintf("No MX record for %s, so replies and bounces have nowhere to arrive.", domain)
}

func checkDKIM(ctx context.Context, r Resolver, name string) string {
	txts, err := r.LookupTXT(ctx, name)
	if notFound(err) {
		return fmt.Sprintf("No DKIM record at %s, so receivers cannot verify the signature.", name)
	}
	if err != nil {
		return fmt.Sprintf("Could not look up the DKIM record at %s: %s.", name, describe(err))
	}
	for _, txt := range txts {
		if tags(txt)["p"] != "" {
			return ""
		}
	}
	return fmt.Sprintf("The DKIM record at %s has no public key (p=).", name)
}

func checkDMARC(ctx context.Context, r Resolver, name string) string {
	txts, err := r.LookupTXT(ctx, name)
	if err != nil && !notFound(err) {
		return fmt.Sprintf("Could not look up the DMARC record at %s: %s.", name, describe(err))
	}
	found := false
	for _, txt := range txts {
		t := tags(txt)
		if !strings.EqualFold(t["v"], "DMARC1") {
			continue
		}
		found = true
		if slices.Contains([]string{"none", "quarantine", "reject"}, strings.ToLower(t["p"])) {
			return ""
		}
	}
	if found {
		return fmt.Sprintf("The DMARC record at %s has no policy (p=none, quarantine or reject).", name)
	}
	return fmt.Sprintf("No DMARC record at %s.", name)
}

func checkPTR(ctx context.Context, r Resolver, host string, ip netip.Addr) string {
	names, err := r.LookupAddr(ctx, ip.String())
	if err != nil && !notFound(err) {
		return fmt.Sprintf("Could not look up the reverse name (PTR) for %s: %s.", ip, describe(err))
	}
	if len(names) == 0 {
		return fmt.Sprintf("No reverse name (PTR) for %s. The server's provider sets it, to %s.", ip, host)
	}
	var others []string
	for _, name := range names {
		name = strings.TrimSuffix(name, ".")
		if !strings.EqualFold(name, host) {
			others = append(others, name)
			continue
		}
		addrs, err := r.LookupHost(ctx, name)
		if err != nil && !notFound(err) {
			return fmt.Sprintf("Could not look up %s: %s.", name, describe(err))
		}
		if slices.Contains(addrs, ip.String()) {
			return ""
		}
		return fmt.Sprintf("The reverse name %s does not resolve back to %s.", name, ip)
	}
	return fmt.Sprintf("The reverse name for %s is %s, not %s.", ip, strings.Join(others, ", "), host)
}

// tags reads a DKIM or DMARC record's "k=v; k=v" list. Keys are lower case;
// whitespace inside a value, as in a long folded key, is dropped.
func tags(record string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(record, ";") {
		k, v, ok := strings.Cut(part, "=")
		if ok {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.Join(strings.Fields(v), "")
		}
	}
	return out
}
