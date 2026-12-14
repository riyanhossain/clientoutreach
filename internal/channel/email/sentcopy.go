package email

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// sentCopyTimeout bounds the copy on its own, so a slow IMAP server cannot
// keep a sent message unconfirmed for long.
const sentCopyTimeout = 15 * time.Second

var errNoSentFolder = errors.New("no folder is marked \\Sent and none is named Sent")

// copyToSent saves msg, exactly as submitted and dated at, to the Sent
// folder of c's mailbox, mailbox id of the pool. The message has gone out
// whatever happens here, so a failure is logged and reported to
// OnSentCopyFailed, and never returned or retried (R10-2).
func (c *Channel) copyToSent(ctx context.Context, id int64, msg []byte, at time.Time) {
	copyCtx, cancel := context.WithTimeout(ctx, sentCopyTimeout)
	defer cancel()
	err := c.appendToSent(copyCtx, msg, at)
	if err == nil {
		return
	}
	slog.WarnContext(ctx, "saving a sent message to its Sent folder failed", "mailbox", id, "err", err)
	if c.cfg.OnSentCopyFailed != nil {
		c.cfg.OnSentCopyFailed(ctx, id)
	}
}

// appendToSent signs in to c's mailbox and appends msg, marked \Seen, to its
// Sent folder. This APPEND is the channel's one write to a mailbox.
func (c *Channel) appendToSent(ctx context.Context, msg []byte, at time.Time) error {
	cl, err := c.dialIMAP(ctx)
	if err != nil {
		return err
	}
	folder, err := sentFolder(cl)
	if err != nil {
		return err
	}
	cmd := cl.Append(folder, int64(len(msg)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagSeen}, Time: at})
	_, werr := cmd.Write(msg)
	cerr := cmd.Close()
	if _, err := cmd.Wait(); err != nil || werr != nil || cerr != nil {
		return fmt.Errorf("imap append to %s: %w", folder, errors.Join(err, werr, cerr))
	}
	_ = cl.Logout().Wait() // the copy is saved; a failed goodbye changes nothing
	return nil
}

// sentFolder returns the folder the server marks \Sent, else the one named
// Sent.
func sentFolder(cl *imapclient.Client) (string, error) {
	boxes, err := cl.List("", "*", nil).Collect()
	if err != nil {
		return "", fmt.Errorf("imap list: %w", err)
	}
	if i := slices.IndexFunc(boxes, func(b *imap.ListData) bool { return slices.Contains(b.Attrs, imap.MailboxAttrSent) }); i >= 0 {
		return boxes[i].Mailbox, nil
	}
	if slices.ContainsFunc(boxes, func(b *imap.ListData) bool { return b.Mailbox == "Sent" }) {
		return "Sent", nil
	}
	return "", errNoSentFolder
}
