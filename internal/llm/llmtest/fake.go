// Package llmtest gives tests a model client that never leaves the process.
package llmtest

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/riyanhossain/clientoutreach/internal/llm"
)

var _ llm.Client = (*Fake)(nil)

// Fake is an llm.Client that returns queued replies in order and records
// every request. It is safe for concurrent use.
type Fake struct {
	mu       sync.Mutex
	replies  []string
	requests []llm.Request
	failNext error
}

// NewFake returns a Fake that answers with replies, one per call, in order.
func NewFake(replies ...string) *Fake {
	return &Fake{replies: slices.Clone(replies)}
}

// Complete records r and returns the next queued reply, or the error set by
// FailNext. With no reply left it returns an error naming the request, so a
// test that makes more calls than it planned for fails clearly.
func (f *Fake) Complete(_ context.Context, r llm.Request) (llm.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r)
	if err := f.failNext; err != nil {
		f.failNext = nil
		return llm.Response{}, err
	}
	if len(f.replies) == 0 {
		return llm.Response{}, fmt.Errorf("llmtest: no reply queued for call %d (task %q, prompt %q)",
			len(f.requests), r.Task, r.PromptID)
	}
	text := f.replies[0]
	f.replies = f.replies[1:]
	return llm.Response{Text: text, Model: "llmtest/fake"}, nil
}

// Requests returns every request Complete has received, in order.
func (f *Fake) Requests() []llm.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// FailNext makes the next Complete return err without using a queued reply.
func (f *Fake) FailNext(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failNext = err
}
