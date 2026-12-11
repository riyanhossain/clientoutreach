package campaign_test

import (
	"context"
	"net"
)

// fakeDNS gives every domain a mail server, except the domains in none,
// which do not exist, and in failing, whose lookups time out. asked lists
// the domains whose MX records were looked up: one per domain checked.
type fakeDNS struct {
	none, failing map[string]bool
	asked         []string
}

func (f *fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	f.asked = append(f.asked, name)
	if err := f.fail(name); err != nil {
		return nil, err
	}
	return []*net.MX{{Host: "mx." + name + ".", Pref: 10}}, nil
}

// LookupHost is asked only after LookupMX found nothing, so it finds nothing.
func (f *fakeDNS) LookupHost(_ context.Context, name string) ([]string, error) {
	return nil, notFound(name)
}

func (f *fakeDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	return nil, notFound(name)
}

func (f *fakeDNS) LookupAddr(_ context.Context, addr string) ([]string, error) {
	return nil, notFound(addr)
}

func (f *fakeDNS) fail(name string) error {
	switch {
	case f.failing[name]:
		return &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	case f.none[name]:
		return notFound(name)
	}
	return nil
}

func notFound(name string) error {
	return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}
