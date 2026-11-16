// Package e2e runs the whole email motion end to end: the real application,
// built through internal/app, against in-process fakes for the clock, the
// model, the map data, the business websites and the mail server. Nothing in
// it reaches the network.
package e2e
