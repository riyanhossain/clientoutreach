package postiz_test

import (
	"net/http"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/channel/postiz"
	"github.com/riyanhossain/clientoutreach/internal/channel/postiz/postiztest"
	"github.com/riyanhossain/clientoutreach/internal/secrets"
)

func TestKeptAccountsReadsTheKeptKey(t *testing.T) {
	fake := postiztest.New(t)
	fake.AddAccount(key, "bluesky", "Example Studio")
	fake.AddAccount("pz-other-bot-key-9d2e", "mastodon", "Another Bot")
	sec, err := secrets.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := postiz.KeptAccounts(t.Context(), fake.URL, sec, &http.Client{}); err == nil {
		t.Fatal("KeptAccounts with no kept key: want an error")
	}

	if err := sec.Set("postiz_key", key); err != nil {
		t.Fatal(err)
	}
	got, err := postiz.KeptAccounts(t.Context(), fake.URL, sec, &http.Client{})
	if err != nil {
		t.Fatalf("KeptAccounts: %v", err)
	}
	if len(got) != 1 || got[0].Network != "bluesky" || got[0].Name != "Example Studio" {
		t.Fatalf("accounts = %+v, want the kept key's one bluesky account", got)
	}
}
