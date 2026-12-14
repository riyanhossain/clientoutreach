package message_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/message"
)

func TestReplySubject(t *testing.T) {
	tests := []struct{ first, want string }{
		{"A note about your site", "Re: A note about your site"},
		{"Re: x", "Re: x"},
		{"RE: x", "RE: x"},
		{"re:x", "re:x"},
	}
	for _, tt := range tests {
		if got := message.ReplySubject(tt.first); got != tt.want {
			t.Errorf("ReplySubject(%q) = %q, want %q", tt.first, got, tt.want)
		}
	}
}
