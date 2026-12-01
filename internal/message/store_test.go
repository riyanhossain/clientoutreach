package message_test

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/store"
	"github.com/riyanhossain/clientoutreach/internal/store/storetest"
)

var start = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

type fixture struct {
	db     *sql.DB
	clk    *clock.Fake
	store  *message.Store
	leadID int64
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := storetest.New(t)
	res, err := db.ExecContext(t.Context(), `INSERT INTO leads (kind, name, website, domain, country, city,
		segment, stage, score_reason, source, source_ref, created_at, updated_at)
		VALUES ('business', 'Example Dental', 'https://example.com', 'example.com', 'US', 'Austin', 'A',
			'found', '', 'osm', 'node/1', 0, 0)`)
	if err != nil {
		t.Fatalf("inserting lead: %v", err)
	}
	leadID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading lead id: %v", err)
	}
	clk := clock.NewFake(start)
	return fixture{db: db, clk: clk, store: message.New(db, clk), leadID: leadID}
}

// draft returns a complete outbound draft for the fixture's lead.
func (f fixture) draft() message.Message {
	return message.Message{
		LeadID:        f.leadID,
		EnrollmentID:  7,
		Channel:       "email",
		Direction:     message.DirectionOut,
		StepNo:        1,
		To:            "info@example.com",
		From:          "hello@example.net",
		Subject:       "Your booking page",
		Body:          "Hello.",
		OriginalBody:  "Hi.",
		Status:        message.StatusDraft,
		ScheduledAt:   start.Add(time.Hour),
		SentAt:        start.Add(2 * time.Hour),
		ExternalID:    "<1@example.net>",
		InReplyTo:     "<0@example.com>",
		PromptID:      "draft.sequence",
		PromptVersion: 3,
		Model:         "example/model",
	}
}

func (f fixture) insert(t *testing.T, m message.Message) int64 {
	t.Helper()
	id, err := f.store.Insert(t.Context(), m)
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	return id
}

func (f fixture) get(t *testing.T, id int64) message.Message {
	t.Helper()
	m, err := f.store.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return m
}

func TestInsertGetRoundTrip(t *testing.T) {
	t.Run("every field set", func(t *testing.T) {
		f := newFixture(t)
		want := f.draft()
		want.ID = f.insert(t, want)
		want.CreatedAt = start
		if got := f.get(t, want.ID); got != want {
			t.Errorf("Get = %+v, want %+v", got, want)
		}
	})

	t.Run("zero times and ids are stored as NULL", func(t *testing.T) {
		f := newFixture(t)
		want := message.Message{LeadID: f.leadID, Channel: "email", Direction: message.DirectionIn,
			From: "info@example.com", To: "hello@example.net", Body: "Thanks.", Status: message.StatusReceived}
		want.ID = f.insert(t, want)
		want.CreatedAt = start

		var nulls int
		err := f.db.QueryRowContext(t.Context(), `SELECT
			(enrollment_id IS NULL) + (step_no IS NULL) + (original_body IS NULL) +
			(scheduled_at IS NULL) + (sent_at IS NULL)
			FROM messages WHERE id = ?`, want.ID).Scan(&nulls)
		if err != nil {
			t.Fatalf("reading row: %v", err)
		}
		if nulls != 5 {
			t.Errorf("%d of 5 unset columns are NULL", nulls)
		}
		if got := f.get(t, want.ID); got != want {
			t.Errorf("Get = %+v, want %+v", got, want)
		}
	})
}

func TestInsertTxIsRolledBackWithItsTransaction(t *testing.T) {
	f := newFixture(t)
	var id int64
	_ = store.InTx(t.Context(), f.db, func(tx *sql.Tx) error {
		var err error
		id, err = f.store.InsertTx(t.Context(), tx, f.draft())
		if err != nil {
			t.Fatalf("InsertTx: %v", err)
		}
		return sql.ErrTxDone // any error rolls back
	})
	if _, err := f.store.Get(t.Context(), id); err == nil {
		t.Error("message survived the rolled-back transaction")
	}
}

func TestGetMissingMessageErrors(t *testing.T) {
	f := newFixture(t)
	if _, err := f.store.Get(t.Context(), 99); err == nil {
		t.Error("Get of a missing message returned no error")
	}
}

func TestUpdateChangesEditableFields(t *testing.T) {
	f := newFixture(t)
	m := f.draft()
	m.ID = f.insert(t, m)
	m.CreatedAt = start
	m.Body, m.OriginalBody, m.Classification = "Edited.", "Hello.", "positive"
	m.ScheduledAt = time.Time{}

	if err := f.store.Update(t.Context(), m); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got := f.get(t, m.ID); got != m {
		t.Errorf("Get = %+v, want %+v", got, m)
	}
}

func TestUpdateMissingMessageErrors(t *testing.T) {
	f := newFixture(t)
	m := f.draft()
	m.ID = 99
	if err := f.store.Update(t.Context(), m); err == nil {
		t.Error("Update of a missing message returned no error")
	}
}

func TestSetStatusChangesStatus(t *testing.T) {
	f := newFixture(t)
	id := f.insert(t, f.draft())
	if err := f.store.SetStatus(t.Context(), id, message.StatusApproved); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}
	if got := f.get(t, id).Status; got != message.StatusApproved {
		t.Errorf("Status = %q, want %q", got, message.StatusApproved)
	}
}

func TestSetStatusRejectsUnknownStatus(t *testing.T) {
	f := newFixture(t)
	id := f.insert(t, f.draft())
	if err := f.store.SetStatus(t.Context(), id, "delivered"); err == nil {
		t.Fatal("SetStatus accepted an unknown status")
	}
	if got := f.get(t, id).Status; got != message.StatusDraft {
		t.Errorf("Status = %q, want it unchanged", got)
	}
}

func TestSetStatusMissingMessageErrors(t *testing.T) {
	f := newFixture(t)
	if err := f.store.SetStatus(t.Context(), 99, message.StatusApproved); err == nil {
		t.Error("SetStatus of a missing message returned no error")
	}
}

func ids(ms []message.Message) []int64 {
	out := make([]int64, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

func TestListByLeadOrdersOldestFirst(t *testing.T) {
	f := newFixture(t)
	first := f.insert(t, f.draft())
	f.clk.Advance(time.Minute)
	second := f.insert(t, f.draft())

	got, err := f.store.ListByLead(t.Context(), f.leadID)
	if err != nil {
		t.Fatalf("ListByLead: %v", err)
	}
	if want := []int64{first, second}; !slices.Equal(ids(got), want) {
		t.Errorf("ListByLead ids = %v, want %v", ids(got), want)
	}
}

func TestListByEnrollmentOrdersBySteps(t *testing.T) {
	f := newFixture(t)
	byStep := map[int]int64{}
	for _, step := range []int{3, 1, 2} {
		m := f.draft()
		m.StepNo = step
		byStep[step] = f.insert(t, m)
	}
	other := f.draft()
	other.EnrollmentID = 8
	f.insert(t, other)

	got, err := f.store.ListByEnrollment(t.Context(), 7)
	if err != nil {
		t.Fatalf("ListByEnrollment: %v", err)
	}
	if want := []int64{byStep[1], byStep[2], byStep[3]}; !slices.Equal(ids(got), want) {
		t.Errorf("ListByEnrollment ids = %v, want %v", ids(got), want)
	}
}

func TestListByStatusOrdersByScheduledAtAndLimits(t *testing.T) {
	f := newFixture(t)
	byHour := map[int]int64{}
	for _, hours := range []int{3, 1, 2} {
		m := f.draft()
		m.Status = message.StatusScheduled
		m.ScheduledAt = start.Add(time.Duration(hours) * time.Hour)
		byHour[hours] = f.insert(t, m)
	}
	f.insert(t, f.draft()) // a draft, not scheduled

	got, err := f.store.ListByStatus(t.Context(), message.StatusScheduled, 2)
	if err != nil {
		t.Fatalf("ListByStatus: %v", err)
	}
	if want := []int64{byHour[1], byHour[2]}; !slices.Equal(ids(got), want) {
		t.Errorf("ListByStatus ids = %v, want %v", ids(got), want)
	}
}

func TestFindByExternalID(t *testing.T) {
	f := newFixture(t)
	m := f.draft()
	m.ExternalID = "<42@example.net>"
	id := f.insert(t, m)
	unsent := f.draft()
	unsent.ExternalID = ""
	f.insert(t, unsent)

	tests := []struct {
		name       string
		externalID string
		wantFound  bool
	}{
		{"known id", "<42@example.net>", true},
		{"unknown id", "<43@example.net>", false},
		{"empty id never matches an unsent message", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := f.store.FindByExternalID(t.Context(), tt.externalID)
			if err != nil {
				t.Fatalf("FindByExternalID: %v", err)
			}
			if found != tt.wantFound {
				t.Fatalf("found = %v, want %v", found, tt.wantFound)
			}
			if found && got.ID != id {
				t.Errorf("ID = %d, want %d", got.ID, id)
			}
		})
	}
}

func TestMessageMailboxIDRoundTrips(t *testing.T) {
	f := newFixture(t)
	res, err := f.db.ExecContext(t.Context(), `INSERT INTO mailboxes (way, address, login, imap_addr,
		smtp_addr, domain, cap_per_day, status, pause_reason, created_at)
		VALUES ('gmail', 'hello@example.net', 'hello@example.net', 'imap.example.net:993',
			'smtp.example.net:587', 'example.net', 20, 'ok', '', 0)`)
	if err != nil {
		t.Fatalf("inserting mailbox: %v", err)
	}
	mailboxID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("reading mailbox id: %v", err)
	}

	tests := []struct {
		name              string
		inserted, updated int64
	}{
		{"inserted with a mailbox, updated to none", mailboxID, 0},
		{"inserted with none, updated to a mailbox", 0, mailboxID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := f.draft()
			m.MailboxID = tt.inserted
			m.ID = f.insert(t, m)
			f.wantMailboxID(t, m.ID, tt.inserted)

			m.MailboxID = tt.updated
			if err := f.store.Update(t.Context(), m); err != nil {
				t.Fatalf("Update: %v", err)
			}
			f.wantMailboxID(t, m.ID, tt.updated)
		})
	}
}

// wantMailboxID checks that message id reads back with want as its MailboxID
// and holds it in mailbox_id, where 0 is NULL.
func (f fixture) wantMailboxID(t *testing.T, id, want int64) {
	t.Helper()
	if got := f.get(t, id).MailboxID; got != want {
		t.Errorf("MailboxID = %d, want %d", got, want)
	}
	var stored sql.NullInt64
	err := f.db.QueryRowContext(t.Context(), `SELECT mailbox_id FROM messages WHERE id = ?`, id).Scan(&stored)
	if err != nil {
		t.Fatalf("reading mailbox_id: %v", err)
	}
	if stored != (sql.NullInt64{Int64: want, Valid: want != 0}) {
		t.Errorf("mailbox_id = %+v, want %d with 0 as NULL", stored, want)
	}
}

func TestMessageActionRoundTrips(t *testing.T) {
	tests := []struct {
		name              string
		inserted, updated string
	}{
		{"an email keeps its empty action", "", ""},
		{"inserted as a connect, updated to a message", "connect", "message"},
		{"inserted as a comment, updated to empty", "comment", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			m := f.draft()
			m.Action = tt.inserted
			m.ID = f.insert(t, m)
			f.wantAction(t, m.ID, tt.inserted)

			m.Action = tt.updated
			if err := f.store.Update(t.Context(), m); err != nil {
				t.Fatalf("Update: %v", err)
			}
			f.wantAction(t, m.ID, tt.updated)
		})
	}
}

// wantAction checks that message id reads back with want as its Action and
// holds it in messages.action.
func (f fixture) wantAction(t *testing.T, id int64, want string) {
	t.Helper()
	if got := f.get(t, id).Action; got != want {
		t.Errorf("Action = %q, want %q", got, want)
	}
	var stored string
	err := f.db.QueryRowContext(t.Context(), `SELECT action FROM messages WHERE id = ?`, id).Scan(&stored)
	if err != nil {
		t.Fatalf("reading action: %v", err)
	}
	if stored != want {
		t.Errorf("messages.action = %q, want %q", stored, want)
	}
}
