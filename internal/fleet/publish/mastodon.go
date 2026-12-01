package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Mastodon app registration parameters confirmed in docs/runbooks/social-publishing.md F5.
const (
	mastodonClientName  = "Outreach"
	mastodonRedirectURI = "http://localhost:7809/integrations/social/mastodon"
	mastodonScopes      = "write:statuses profile write:media"
	mastodonWebsite     = "http://localhost:7809"
	registerTimeout     = 15 * time.Second
	maxAppResponseBytes = 64 << 10
)

var (
	errRefusedAddress = errors.New("refused non-public address")

	// Special-use ranges that IsGlobalUnicast and IsPrivate let through
	// (matching internal/sitecheck/safeclient.go).
	refusedRanges = []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
	}
	nat64          = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour      = netip.MustParsePrefix("2002::/16")
	ipv4Compatible = netip.MustParsePrefix("::/96")
)

// validateMastodonServer ensures raw is an https URL with a public host and no
// path, query, fragment or userinfo, returning its normalised origin without a
// trailing slash.
func validateMastodonServer(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("mastodon server address is required")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", errors.New("mastodon server address is not a valid URL")
	}
	if u.Scheme != "https" {
		return "", errors.New("mastodon server address must use https")
	}
	if u.User != nil {
		return "", errors.New("mastodon server address must not include credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("mastodon server address must not include a query or fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return "", errors.New("mastodon server address must not include a path")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if err := checkPublicHost(host); err != nil {
		return "", err
	}
	port := u.Port()
	if port != "" {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return "", errors.New("mastodon server address has an invalid port")
		}
	}
	originHost := host
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		originHost = "[" + host + "]"
	}
	if port != "" && port != "443" {
		originHost = net.JoinHostPort(host, port)
	}
	return "https://" + originHost, nil
}

func checkPublicHost(host string) error {
	if host == "" {
		return errors.New("mastodon server address must include a host")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicIP(ip) {
			return errors.New("mastodon server address must be a public host")
		}
		return nil
	}
	if strings.HasPrefix(host, ".") || strings.Contains(host, "..") || !strings.Contains(host, ".") {
		return errors.New("mastodon server address must be a public host")
	}
	if host == "localhost" {
		return errors.New("mastodon server address must be a public host")
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".lan", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return errors.New("mastodon server address must be a public host")
		}
	}
	return nil
}

func publicIP(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() ||
		slices.ContainsFunc(refusedRanges, func(p netip.Prefix) bool { return p.Contains(a) }) {
		return false
	}
	return !slices.ContainsFunc(embeddedIPv4(a), func(v4 netip.Addr) bool { return !publicIP(v4) })
}

func embeddedIPv4(a netip.Addr) []netip.Addr {
	if !a.Is6() {
		return nil
	}
	b := a.As16()
	switch {
	case nat64.Contains(a), ipv4Compatible.Contains(a):
		return []netip.Addr{netip.AddrFrom4([4]byte(b[12:]))}
	case sixToFour.Contains(a):
		return []netip.Addr{netip.AddrFrom4([4]byte(b[2:6]))}
	}
	return nil
}

// registerMastodonApp registers an OAuth application on server (POST
// /api/v1/apps) with Postiz's callback and confirmed scopes, no redirects, a
// timeout and a response size limit. No error carries credentials or response
// text (invariant R5-6).
func (s *Service) registerMastodonApp(ctx context.Context, server string) (clientID, clientSecret string, err error) {
	ctx, cancel := context.WithTimeout(ctx, s.registerTimeout)
	defer cancel()

	payload, err := json.Marshal(map[string]string{
		"client_name":   mastodonClientName,
		"redirect_uris": mastodonRedirectURI,
		"scopes":        mastodonScopes,
		"website":       mastodonWebsite,
	})
	if err != nil {
		return "", "", fmt.Errorf("registering mastodon app: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/api/v1/apps", bytes.NewReader(payload))
	if err != nil {
		return "", "", fmt.Errorf("registering mastodon app: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	res, err := s.mastodonClient().Do(req)
	if err != nil {
		return "", "", fmt.Errorf("registering mastodon app: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return "", "", fmt.Errorf("registering mastodon app: server redirected (%d)", res.StatusCode)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return "", "", fmt.Errorf("registering mastodon app: server answered %d", res.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAppResponseBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("registering mastodon app: reading answer: %w", err)
	}
	if len(raw) > maxAppResponseBytes {
		return "", "", errors.New("registering mastodon app: server answer is too large")
	}

	var answer struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	// Do not wrap the json error: it can quote response bytes containing secrets.
	if json.Unmarshal(raw, &answer) != nil {
		return "", "", errors.New("registering mastodon app: server answer is malformed")
	}
	clientID, clientSecret, err = validateCredentials("mastodon", answer.ClientID, answer.ClientSecret)
	if err != nil {
		return "", "", errors.New("registering mastodon app: server answer is missing client credentials")
	}
	return clientID, clientSecret, nil
}

// mastodonClient returns an HTTP client that never follows redirects and, when
// using the default transport, dials only resolved public IP addresses.
func (s *Service) mastodonClient() *http.Client {
	var tr http.RoundTripper
	if s.hc != nil && s.hc.Transport != nil && s.hc.Transport != http.DefaultTransport {
		tr = s.hc.Transport
	} else {
		var d net.Dialer
		// Proxy stays nil so a proxy cannot bypass the resolved-IP check.
		tr = &http.Transport{DialContext: publicDialer(s.lookup, d.DialContext)}
	}
	return &http.Client{
		Transport:     tr,
		Timeout:       s.registerTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func publicDialer(
	lookup func(ctx context.Context, host string) ([]netip.Addr, error),
	dial func(ctx context.Context, network, address string) (net.Conn, error),
) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		var addrs []netip.Addr
		if a, parseErr := netip.ParseAddr(host); parseErr == nil {
			addrs = []netip.Addr{a}
		} else {
			addrs, err = lookup(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(addrs) == 0 {
				return nil, &net.DNSError{Err: "no addresses", Name: host, IsNotFound: true}
			}
		}
		for _, a := range addrs {
			if !publicIP(a) {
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
