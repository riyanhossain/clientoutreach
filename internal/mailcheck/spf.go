package mailcheck

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// spfLookupLimit is RFC 7208's cap on DNS lookups in one SPF evaluation;
// receivers treat a record that needs more as broken.
const spfLookupLimit = 10

var errTooManyLookups = errors.New("too many SPF lookups")

func checkSPF(ctx context.Context, r Resolver, domain string, ip netip.Addr) string {
	recs, err := spfRecords(ctx, r, domain)
	switch {
	case err != nil:
		return fmt.Sprintf("Could not look up the SPF record for %s: %s.", domain, describe(err))
	case len(recs) == 0:
		return fmt.Sprintf("No SPF record for %s.", domain)
	case len(recs) > 1:
		return fmt.Sprintf("There is more than one SPF record for %s; receivers treat that as broken.", domain)
	}
	e := &spfEval{r: r, ip: ip}
	pass, err := e.pass(ctx, domain, recs[0])
	switch {
	case errors.Is(err, errTooManyLookups):
		return fmt.Sprintf("The SPF record for %s needs more than %d DNS lookups; receivers treat that as broken.", domain, spfLookupLimit)
	case err != nil:
		return fmt.Sprintf("Could not read the whole SPF record for %s: %s.", domain, describe(err))
	case !pass:
		return fmt.Sprintf("The SPF record for %s does not authorise %s, the mail server's address.", domain, ip)
	}
	return ""
}

// spfRecords returns the domain's "v=spf1" TXT records.
func spfRecords(ctx context.Context, r Resolver, domain string) ([]string, error) {
	txts, err := r.LookupTXT(ctx, domain)
	if notFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var recs []string
	for _, txt := range txts {
		if f := strings.Fields(txt); len(f) > 0 && strings.EqualFold(f[0], "v=spf1") {
			recs = append(recs, strings.ToLower(txt))
		}
	}
	return recs, nil
}

// spfEval decides whether ip gets an SPF pass. It reads the mechanisms a mail
// server's record uses (ip4, a, mx, include, all, and redirect); ptr, exists
// and macros never match, so a record relying on them reads as not passing.
type spfEval struct {
	r       Resolver
	ip      netip.Addr
	lookups int
}

func (e *spfEval) pass(ctx context.Context, domain, record string) (bool, error) {
	redirect := ""
	for _, term := range strings.Fields(record)[1:] {
		if name, value, ok := strings.Cut(term, "="); ok && !strings.ContainsAny(name, ":/") {
			if name == "redirect" {
				redirect = value
			}
			continue
		}
		qualifier := byte('+')
		if strings.ContainsRune("+-~?", rune(term[0])) {
			qualifier, term = term[0], term[1:]
		}
		matched, err := e.match(ctx, domain, term)
		if err != nil || matched {
			return matched && qualifier == '+', err
		}
	}
	if redirect == "" {
		return false, nil
	}
	return e.include(ctx, redirect)
}

func (e *spfEval) match(ctx context.Context, domain, term string) (bool, error) {
	switch {
	case term == "all":
		return true, nil
	case strings.HasPrefix(term, "ip4:"):
		addr, bits := spfTarget(":"+term[len("ip4:"):], "")
		return e.within(addr, bits), nil
	case term == "a" || strings.HasPrefix(term, "a:") || strings.HasPrefix(term, "a/"):
		host, bits := spfTarget(term[1:], domain)
		return e.hostMatches(ctx, host, bits)
	case term == "mx" || strings.HasPrefix(term, "mx:") || strings.HasPrefix(term, "mx/"):
		host, bits := spfTarget(term[2:], domain)
		return e.mxMatches(ctx, host, bits)
	case strings.HasPrefix(term, "include:"):
		return e.include(ctx, term[len("include:"):])
	case term == "ptr" || strings.HasPrefix(term, "ptr:") || strings.HasPrefix(term, "exists:"):
		return false, e.count()
	}
	return false, nil
}

// include reports whether domain's own record gives ip a pass.
func (e *spfEval) include(ctx context.Context, domain string) (bool, error) {
	if err := e.count(); err != nil {
		return false, err
	}
	recs, err := spfRecords(ctx, e.r, domain)
	if err != nil || len(recs) != 1 {
		return false, err
	}
	return e.pass(ctx, domain, recs[0])
}

func (e *spfEval) hostMatches(ctx context.Context, host string, bits int) (bool, error) {
	if err := e.count(); err != nil {
		return false, err
	}
	addrs, err := e.r.LookupHost(ctx, host)
	if err != nil && !notFound(err) {
		return false, err
	}
	for _, a := range addrs {
		if e.within(a, bits) {
			return true, nil
		}
	}
	return false, nil
}

func (e *spfEval) mxMatches(ctx context.Context, domain string, bits int) (bool, error) {
	if err := e.count(); err != nil {
		return false, err
	}
	mxs, err := e.r.LookupMX(ctx, domain)
	if err != nil && !notFound(err) {
		return false, err
	}
	for _, mx := range mxs {
		host := strings.TrimSuffix(mx.Host, ".")
		if host == "" {
			continue
		}
		if ok, err := e.hostMatches(ctx, host, bits); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

func (e *spfEval) count() error {
	e.lookups++
	if e.lookups > spfLookupLimit {
		return errTooManyLookups
	}
	return nil
}

// within reports whether ip is in addr's network of the given prefix length.
func (e *spfEval) within(addr string, bits int) bool {
	a, err := netip.ParseAddr(addr)
	if err != nil || !a.Is4() {
		return false
	}
	p, err := a.Prefix(bits)
	return err == nil && p.Contains(e.ip)
}

// spfTarget reads a mechanism's ":name/len" tail; the name defaults to
// domain and the length to 32. An IPv6 length after "//" is ignored.
func spfTarget(tail, domain string) (string, int) {
	tail, cidr, _ := strings.Cut(tail, "/")
	cidr, _, _ = strings.Cut(cidr, "/")
	bits := 32
	if n, err := strconv.Atoi(cidr); err == nil && n >= 0 && n <= 32 {
		bits = n
	}
	if name, ok := strings.CutPrefix(tail, ":"); ok && name != "" {
		return name, bits
	}
	return domain, bits
}
