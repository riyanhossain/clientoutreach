package llm

import (
	"context"
	"net/http"
	"time"
)

const (
	probeTimeout   = 30 * time.Second
	probeMaxTokens = 8
)

// probeClient follows no redirect, so a test reaches only the address the
// owner typed.
var probeClient = &http.Client{
	Timeout:       probeTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Probe asks model at baseURL one tiny question with key, which may be empty,
// and returns the provider's HTTP status. It is the connection test run
// before a key or an address is saved: nothing is logged and no budget is
// checked. err is set only when the provider could not be reached.
func Probe(ctx context.Context, baseURL, key, model string) (status int, err error) {
	body := chatRequest{
		Model:     model,
		Messages:  []chatMessage{{Role: "user", Content: "Reply with the word OK."}},
		MaxTokens: probeMaxTokens,
	}
	status, _, err = post(ctx, probeClient, baseURL, key, body)
	return status, err
}
