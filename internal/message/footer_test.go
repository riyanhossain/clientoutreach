package message_test

import (
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/message"
	"github.com/riyanhossain/clientoutreach/internal/settings"
)

func TestFooterGolden(t *testing.T) {
	tests := []struct {
		name    string
		profile settings.OwnerProfile
		want    string
	}{
		{
			name: "full profile",
			profile: settings.OwnerProfile{Name: "Alex Example", BusinessName: "Example Studio",
				BusinessAddress: "1 Example Street, Springfield"},
			want: "\n\nAlex Example\nExample Studio\n1 Example Street, Springfield\n\n" +
				`If you'd rather not hear from me, reply with "stop" and I won't contact you again.`,
		},
		{
			name: "empty business name",
			profile: settings.OwnerProfile{Name: "Alex Example",
				BusinessAddress: "1 Example Street, Springfield"},
			want: "\n\nAlex Example\n1 Example Street, Springfield\n\n" +
				`If you'd rather not hear from me, reply with "stop" and I won't contact you again.`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := message.Footer(tt.profile); got != tt.want {
				t.Errorf("Footer =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestFooterAppendedToABodyLeavesOneBlankLine(t *testing.T) {
	p := settings.OwnerProfile{Name: "Alex Example"}
	want := "Thanks for reading.\n\nAlex Example\n\n" + message.OptOutLine
	if got := "Thanks for reading." + message.Footer(p); got != want {
		t.Errorf("body + Footer =\n%q\nwant\n%q", got, want)
	}
}
