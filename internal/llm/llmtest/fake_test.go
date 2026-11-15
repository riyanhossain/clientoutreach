package llmtest_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/llm"
	"github.com/riyanhossain/clientoutreach/internal/llm/llmtest"
)

func TestFakeReturnsRepliesInOrderAndRecordsRequests(t *testing.T) {
	f := llmtest.NewFake("first", "second")
	reqs := []llm.Request{
		{Task: "score", PromptID: "score.fit", PromptVersion: 1, User: "a", LeadID: 1},
		{Task: "draft", PromptID: "draft.first", PromptVersion: 2, User: "b", LeadID: 2},
	}

	var got []string
	for _, r := range reqs {
		resp, err := f.Complete(t.Context(), r)
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		got = append(got, resp.Text)
	}

	if !reflect.DeepEqual(got, []string{"first", "second"}) {
		t.Errorf("replies = %q, want first then second", got)
	}
	if !reflect.DeepEqual(f.Requests(), reqs) {
		t.Errorf("Requests() = %+v, want %+v", f.Requests(), reqs)
	}
}

func TestFakeFailNextReturnsErrorOnceWithoutUsingAReply(t *testing.T) {
	f := llmtest.NewFake("only")
	boom := errors.New("boom")
	f.FailNext(boom)

	if _, err := f.Complete(t.Context(), llm.Request{Task: "score"}); !errors.Is(err, boom) {
		t.Errorf("first Complete error = %v, want boom", err)
	}
	resp, err := f.Complete(t.Context(), llm.Request{Task: "score"})
	if err != nil || resp.Text != "only" {
		t.Errorf("second Complete = %q, %v; want the queued reply", resp.Text, err)
	}
	if n := len(f.Requests()); n != 2 {
		t.Errorf("recorded %d requests, want 2", n)
	}
}

func TestFakeOutOfRepliesReturnsClearError(t *testing.T) {
	f := llmtest.NewFake()

	_, err := f.Complete(t.Context(), llm.Request{Task: "score", PromptID: "score.fit"})

	if err == nil || !strings.Contains(err.Error(), "no reply queued") || !strings.Contains(err.Error(), "score.fit") {
		t.Errorf("error = %v, want one saying no reply is queued for score.fit", err)
	}
}
