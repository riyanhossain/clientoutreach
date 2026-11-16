package app

import (
	"context"
	"net/http"
)

// ModelConnection is the body of a bot's POST /fleet/v1/connections/model
// (architecture-fleet §7). Key is a secret: the fleet passes it to the bot
// in this one request and never keeps, logs or records it.
type ModelConnection struct {
	BaseURL string            `json:"base_url"`
	Key     string            `json:"key"`
	Models  map[string]string `json:"models"`
	Test    bool              `json:"test"`
}

// MailboxConnection is the body of a bot's POST /fleet/v1/connections/mailbox.
// Password is a secret, passed through as ModelConnection.Key is.
type MailboxConnection struct {
	Way      string `json:"way"`
	Address  string `json:"address"`
	Login    string `json:"login"`
	Password string `json:"password"`
	IMAPAddr string `json:"imap_addr"`
	SMTPAddr string `json:"smtp_addr"`
	Test     bool   `json:"test"`
}

// ConnectResult is a bot's answer to a connection call: whether the test
// passed, which also means the connection is kept unless the call only
// tested, and what the test found, in the owner's words.
type ConnectResult struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ConnectModel passes c to the model connection of the bot in slot.
func (a *App) ConnectModel(ctx context.Context, slot int, c ModelConnection) (ConnectResult, error) {
	return a.connect(ctx, slot, "/fleet/v1/connections/model", c, c.Test)
}

// ConnectMailbox passes c to the mailbox connection of the bot in slot.
func (a *App) ConnectMailbox(ctx context.Context, slot int, c MailboxConnection) (ConnectResult, error) {
	return a.connect(ctx, slot, "/fleet/v1/connections/mailbox", c, c.Test)
}

// connect posts body to the bot in slot. a.call's errors name the bot and
// the path, never the body. Once a connection is kept the bot's summary is
// read again, because the screens show which steps are done from its Setup.
func (a *App) connect(ctx context.Context, slot int, path string, body any, testOnly bool) (ConnectResult, error) {
	b, err := a.bot(ctx, slot)
	if err != nil {
		return ConnectResult{}, err
	}
	var res ConnectResult
	if err := a.call(ctx, http.MethodPost, b.Container, path, body, &res); err != nil {
		return ConnectResult{}, err
	}
	if res.OK && !testOnly {
		sum, err := a.readSummary(ctx, b.Container)
		a.recordRead(ctx, slot, sum, err)
	}
	return res, nil
}
