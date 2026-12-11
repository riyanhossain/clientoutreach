package jobs_test

import (
	"context"
	"encoding/json"
	"testing"
)

// ledgerSend stands in for message.send under invariant 2: it records the
// intent to send a message before sending it, and a run that finds the
// intent already recorded sends nothing. The intents outlive the queue, as
// the send ledger outlives the process.
type ledgerSend struct {
	intents map[int64]bool
	sent    int
	kill    func()
}

func (s *ledgerSend) handle(_ context.Context, payload json.RawMessage) error {
	var p struct {
		MessageID int64 `json:"message_id"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if s.intents[p.MessageID] {
		return nil
	}
	s.intents[p.MessageID] = true
	s.sent++
	if s.kill != nil {
		s.kill()
	}
	return nil
}

func TestRerunSendJobSendsNothingTwice(t *testing.T) {
	f := newFixture(t)
	ctx, kill := context.WithCancel(t.Context())
	send := &ledgerSend{intents: map[int64]bool{}, kill: kill}
	f.q.Register("message.send", send.handle)
	id, err := f.q.Enqueue(t.Context(), "message.send", map[string]int64{"message_id": 7})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	f.mustRunKilled(t, ctx)

	f = f.restart()
	send.kill = nil
	f.q.Register("message.send", send.handle)
	if n := f.mustRunOnce(t); n != 1 {
		t.Fatalf("RunOnce after the restart ran %d jobs, want the orphaned send to run again", n)
	}

	if send.sent != 1 || len(send.intents) != 1 {
		t.Errorf("sent %d times with %d intents, want the second run to change nothing", send.sent, len(send.intents))
	}
	if job := f.mustJob(t, id); job.status != "done" || job.attempts != 0 {
		t.Errorf("job = %+v, want done with no attempt counted", job)
	}
}
