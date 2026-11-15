package sitecheck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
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

// public reports whether a may be fetched. IsGlobalUnicast rules out
// loopback, link-local (including cloud metadata), multicast and unspecified
// addresses; IsPrivate rules out private and unique-local ones.
func public(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate()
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
