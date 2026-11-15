package sitecheck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"time"
)

const (
	requestTimeout = 15 * time.Second
	maxBodyBytes   = 2 << 20
	maxRedirects   = 5
	userAgent      = "outreach-sitecheck/1.0"
)

// errRefusedAddress is returned for a host that resolves to an address the
// checker must never reach: the owner's own machine or network.
var errRefusedAddress = errors.New("refused address")

type (
	lookupFunc func(ctx context.Context, host string) ([]netip.Addr, error)
	dialFunc   func(ctx context.Context, network, address string) (net.Conn, error)
)

// NewSafeClient returns the client for fetching untrusted public sites. It
// connects only to public addresses, checked on the resolved address of every
// connection, so neither a name pointing at the owner's network nor a redirect
// to one gets through. It follows at most 5 redirects, over http and https
// only. Each request has 15 seconds, and every response body ends after 2 MB.
func NewSafeClient() *http.Client {
	var d net.Dialer
	lookup := func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}
	return newSafeClient(lookup, d.DialContext)
}

func newSafeClient(lookup lookupFunc, dial dialFunc) *http.Client {
	// Proxy stays nil: a proxy would connect on the client's behalf and so
	// skip the address check.
	tr := &http.Transport{DialContext: publicDialer(lookup, dial)}
	return &http.Client{
		Transport:     limitedTransport{base: tr},
		Timeout:       requestTimeout,
		CheckRedirect: checkRedirect,
	}
}

// publicDialer resolves the host itself and dials only when every address it
// resolves to is public, so a name cannot pass the check with one address and
// connect with another.
func publicDialer(lookup lookupFunc, dial dialFunc) dialFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addrs, err := resolve(ctx, lookup, host)
		if err != nil {
			return nil, err
		}
		for _, a := range addrs {
			if !public(a) {
				return nil, fmt.Errorf("%s resolves to %s: %w", host, a, errRefusedAddress)
			}
		}
		for _, a := range addrs {
			var conn net.Conn
			if conn, err = dial(ctx, network, net.JoinHostPort(a.String(), port)); err == nil {
				return conn, nil
			}
		}
		return nil, err
	}
}

// resolve returns host's addresses, or host itself when it is an IP address.
func resolve(ctx context.Context, lookup lookupFunc, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a}, nil
	}
	addrs, err := lookup(ctx, host)
	if err == nil && len(addrs) == 0 {
		err = &net.DNSError{Err: "no addresses", Name: host, IsNotFound: true}
	}
	return addrs, err
}

// refusedRanges are special-use IPv4 ranges that IsGlobalUnicast and
// IsPrivate let through: shared address space (carrier NAT, and VPNs such as
// Tailscale), "this network", IETF protocol assignments, benchmarking and
// reserved.
var refusedRanges = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

// IPv6 ranges that carry an IPv4 address a network may translate them to.
var (
	nat64          = netip.MustParsePrefix("64:ff9b::/96")   // RFC 6052
	nat64Local     = netip.MustParsePrefix("64:ff9b:1::/48") // RFC 8215
	sixToFour      = netip.MustParsePrefix("2002::/16")      // RFC 3056
	ipv4Compatible = netip.MustParsePrefix("::/96")          // deprecated
)

// public reports whether a may be fetched. IsGlobalUnicast rules out
// loopback, link-local (including cloud metadata), multicast and unspecified
// addresses; IsPrivate rules out private and unique-local ones; then the
// special-use ranges. An IPv6 address that carries an IPv4 one passes only
// if that IPv4 address does too.
func public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() ||
		slices.ContainsFunc(refusedRanges, func(p netip.Prefix) bool { return p.Contains(a) }) {
		return false
	}
	return !slices.ContainsFunc(embeddedIPv4(a), func(v4 netip.Addr) bool { return !public(v4) })
}

// embeddedIPv4 returns the IPv4 addresses inside an IPv6 address a.
func embeddedIPv4(a netip.Addr) []netip.Addr {
	b := a.As16()
	last := netip.AddrFrom4([4]byte(b[12:]))
	switch {
	case !a.Is6():
		return nil
	case nat64.Contains(a), ipv4Compatible.Contains(a):
		return []netip.Addr{last}
	case nat64Local.Contains(a):
		// The operator picks the prefix length inside this range, so both
		// the /48 and the /96 positions are checked.
		return []netip.Addr{netip.AddrFrom4([4]byte{b[6], b[7], b[9], b[10]}), last}
	case sixToFour.Contains(a):
		return []netip.Addr{netip.AddrFrom4([4]byte(b[2:6]))}
	}
	return nil
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("more than %d redirects", maxRedirects)
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return fmt.Errorf("redirect to a %q address", req.URL.Scheme)
	}
	return nil
}

// limitedTransport names the program in every request and ends every
// response body after maxBodyBytes, so an endless body cannot hold a check.
type limitedTransport struct{ base http.RoundTripper }

func (t limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", userAgent)
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, maxBodyBytes), resp.Body}
	return resp, nil
}
