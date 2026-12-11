package inbox_test

import (
	"testing"
	"time"
)

func TestAStopFiledAsJunkIsFetched(t *testing.T) {
	e := newEnv(t)
	s := e.contacted(t, "acme")
	e.srv.DeliverToJunk("Date: " + e.clock.Now().Format(time.RFC1123Z) + "\nFrom: " + s.address +
		"\nTo: outreach@example.com\nMessage-ID: <unsub@acme.example.com>\nSubject: unsubscribe\n\n")

	e.refresh(t)

	e.stopHonoured(t, s, "unsub@acme.example.com")
}
