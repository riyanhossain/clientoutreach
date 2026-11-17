package mailcheck_test

import (
	"context"
	"net"
	"sync"
	"time"
)

// fakeDNS answers from maps, so no test touches the network. A name with no
// entry answers "not found", as a real resolver does for NXDOMAIN.
type fakeDNS struct {
	mx   map[string][]*net.MX
	txt  map[string][]string
	ptr  map[string][]string // keyed by IP address
	host map[string][]string
	errs map[string]error // a name here fails with this error in every lookup
	hang bool             // every lookup waits until its context ends

	mu        sync.Mutex
	deadlines []time.Duration // time left on each lookup's context; -1 when it had none
}

func (f *fakeDNS) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	if err := f.start(ctx, name); err != nil {
		return nil, err
	}
	return found(f.mx[name], name)
}

func (f *fakeDNS) LookupTXT(ctx context.Context, name string) ([]string, error) {
	if err := f.start(ctx, name); err != nil {
		return nil, err
	}
	return found(f.txt[name], name)
}

func (f *fakeDNS) LookupAddr(ctx context.Context, addr string) ([]string, error) {
	if err := f.start(ctx, addr); err != nil {
		return nil, err
	}
	return found(f.ptr[addr], addr)
}

func (f *fakeDNS) LookupHost(ctx context.Context, host string) ([]string, error) {
	if err := f.start(ctx, host); err != nil {
		return nil, err
	}
	return found(f.host[host], host)
}

func (f *fakeDNS) start(ctx context.Context, name string) error {
	f.mu.Lock()
	left := time.Duration(-1)
	if dl, ok := ctx.Deadline(); ok {
		left = time.Until(dl)
	}
	f.deadlines = append(f.deadlines, left)
	f.mu.Unlock()
	if f.hang {
		<-ctx.Done()
		return &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	}
	if err := f.errs[name]; err != nil {
		return err
	}
	return ctx.Err()
}

func found[T any](v []T, name string) ([]T, error) {
	if len(v) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	return v, nil
}

const (
	testDomain   = "example.com"
	testSelector = "mail"
	testHost     = "mail.example.com"
	testIP       = "192.0.2.10"
)

// goodDNS has every record a sending domain needs, all pointing at testIP.
func goodDNS() *fakeDNS {
	return &fakeDNS{
		mx: map[string][]*net.MX{testDomain: {{Host: testHost + ".", Pref: 10}}},
		txt: map[string][]string{
			testDomain: {"google-site-verification=abc", "v=spf1 ip4:" + testIP + " -all"},
			testSelector + "._domainkey." + testDomain: {"v=DKIM1; k=rsa; p=MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAexample"},
			"_dmarc." + testDomain:                     {"v=DMARC1; p=quarantine; rua=mailto:dmarc@example.com"},
		},
		ptr:  map[string][]string{testIP: {testHost + "."}},
		host: map[string][]string{testHost: {testIP}},
	}
}
