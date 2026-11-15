package safety_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/actionlog"
	"github.com/riyanhossain/clientoutreach/internal/notify"
)

func TestChannelStateIsDisabledWithoutARow(t *testing.T) {
	e := newEnv(t)

	if st := e.channelState(t, "linkedin"); st.Status != "disabled" || st.Reason != "" || !st.LastSuccess.IsZero() {
		t.Errorf("state = %+v, want disabled with no reason and no success", st)
	}
	l := e.lead(t, "Example Dental", "example.com", "US")
	checkReason(t, e.authorize(t, e.send(t, l, "linkedin", "message", "example-dental")), "channel_stopped")
}

func TestStopChannelBlocksAndAlerts(t *testing.T) {
	e := newEnv(t)

	if err := e.guard.StopChannel(t.Context(), "email", "login failed"); err != nil {
		t.Fatalf("StopChannel: %v", err)
	}

	if st := e.channelState(t, "email"); st.Status != "stopped" || st.Reason != "login failed" {
		t.Errorf("state = %+v, want stopped because login failed", st)
	}
	stopped := e.actions(t, actionlog.ChannelStopped)
	if len(stopped) != 1 || stopped[0].Channel != "email" || stopped[0].Reason != "login failed" {
		t.Errorf("channel.stopped actions = %+v, want one for email with the reason", stopped)
	}
	alerts := e.alerts(t)
	if len(alerts) != 1 || alerts[0].Kind != notify.KindChannelStopped || alerts[0].Body != "login failed" {
		t.Errorf("alerts = %+v, want one channel_stopped alert with the reason", alerts)
	}
	l := e.lead(t, "Example Dental", "example.com", "US")
	checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", to)), "channel_stopped")
}

func TestResumeChannelAllowsSendsAgain(t *testing.T) {
	e := newEnv(t)
	if err := e.guard.StopChannel(t.Context(), "email", "login failed"); err != nil {
		t.Fatalf("StopChannel: %v", err)
	}

	e.resume(t, "email")

	if st := e.channelState(t, "email"); st.Status != "ok" || st.Reason != "" {
		t.Errorf("state = %+v, want ok with no reason", st)
	}
	// newEnv turned the email channel on once already.
	if resumed := e.actions(t, actionlog.ChannelResumed); len(resumed) != 2 || resumed[0].Channel != "email" {
		t.Errorf("channel.resumed actions = %+v, want two for email", resumed)
	}
	l := e.lead(t, "Example Dental", "example.com", "US")
	checkReason(t, e.authorize(t, e.send(t, l, "email", "first_contact", to)), "")
}
