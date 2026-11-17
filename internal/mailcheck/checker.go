// Package mailcheck makes the read-only DNS checks for the owner's mail
// server: a sending domain's preflight records and the server's address on
// public blocklists. It only reads DNS; nothing is sent or registered.
package mailcheck

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"
)

const (
	// lookupTimeout bounds one DNS lookup, and callTimeout a whole Domain or
	// Blocklists call, so a dead resolver cannot hold up the job that asked.
	lookupTimeout = 3 * time.Second
	callTimeout   = 20 * time.Second
)

// Resolver is the part of DNS the checks read. *net.Resolver satisfies it.
type Resolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
	LookupAddr(ctx context.Context, addr string) ([]string, error)
	LookupHost(ctx context.Context, host string) ([]string, error)
}

// Checker runs the checks against one Resolver.
type Checker struct {
	r             Resolver
	lookupTimeout time.Duration
	callTimeout   time.Duration
}

// New returns a Checker that reads DNS through r.
func New(r Resolver) *Checker {
	return &Checker{r: r, lookupTimeout: lookupTimeout, callTimeout: callTimeout}
}

// bounded gives every lookup its own short deadline.
type bounded struct {
	r       Resolver
	timeout time.Duration
}

func (b bounded) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	ctx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	return b.r.LookupMX(ctx, name)
}

func (b bounded) LookupTXT(ctx context.Context, name string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	return b.r.LookupTXT(ctx, name)
}

func (b bounded) LookupAddr(ctx context.Context, addr string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	return b.r.LookupAddr(ctx, addr)
}

func (b bounded) LookupHost(ctx context.Context, host string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	return b.r.LookupHost(ctx, host)
}

// start bounds a whole call and returns the resolver its lookups go through.
func (c *Checker) start(ctx context.Context) (context.Context, context.CancelFunc, Resolver) {
	ctx, cancel := context.WithTimeout(ctx, c.callTimeout)
	return ctx, cancel, bounded{r: c.r, timeout: c.lookupTimeout}
}

func parseIPv4(s string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(s)
	if err != nil || !ip.Is4() {
		return netip.Addr{}, fmt.Errorf("mailcheck: %q is not an IPv4 address", s)
	}
	return ip, nil
}

// notFound reports whether DNS answered that the name has no such record.
func notFound(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) && dnsErr.IsNotFound
}

// describe says in plain words why a lookup gave no answer.
func describe(err error) string {
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &dnsErr) && dnsErr.IsTimeout:
		return "the lookup timed out"
	case errors.As(err, &dnsErr) && dnsErr.Err != "":
		return "the lookup failed: " + dnsErr.Err
	default:
		return "the lookup failed"
	}
}
