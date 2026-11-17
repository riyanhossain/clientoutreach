package mailcheck

import "time"

// LookupTimeout is the deadline each lookup gets.
const LookupTimeout = lookupTimeout

// NewWithTimeouts is New with shorter bounds, so a test can watch a call give
// up on a resolver that never answers.
func NewWithTimeouts(r Resolver, lookup, call time.Duration) *Checker {
	return &Checker{r: r, lookupTimeout: lookup, callTimeout: call}
}
