package host

import (
	"context"
	"log/slog"
)

// agentKey marks a context as an agent's: the host builds and runs each
// agent under one, and every package logs with the context it was given.
type agentKey struct{}

func withAgent(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, agentKey{}, id)
}

// LogHandler returns next, adding agent=<id> to every line logged with an
// agent's context, so one agent's lines stand apart in the service's log.
func LogHandler(next slog.Handler) slog.Handler { return logHandler{next} }

type logHandler struct{ slog.Handler }

func (h logHandler) Handle(ctx context.Context, r slog.Record) error {
	if id, ok := ctx.Value(agentKey{}).(string); ok {
		r.AddAttrs(slog.String("agent", id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs)}
}

func (h logHandler) WithGroup(name string) slog.Handler { return logHandler{h.Handler.WithGroup(name)} }
