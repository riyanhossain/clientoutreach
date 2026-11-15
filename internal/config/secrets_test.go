package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/config"
)

// writeSecrets writes content to a secrets file with the given mode. Chmod
// runs after the write so the umask cannot change the mode under test.
func writeSecrets(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secrets.env")
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadSecretsMissingFileIsEmpty(t *testing.T) {
	s, err := config.LoadSecrets(filepath.Join(t.TempDir(), "secrets.env"))
	if err != nil {
		t.Fatalf("LoadSecrets: %v", err)
	}
	if s.OpenRouterAPIKey != "" || s.EmailAddress != "" || s.EmailLogin != "" || s.EmailAppPassword != "" {
		t.Errorf("LoadSecrets of missing file = %+v, want empty credentials", s)
	}
}

func TestLoadSecretsRejectsWorldReadableFile(t *testing.T) {
	path := writeSecrets(t, "OPENROUTER_API_KEY=test-key\n", 0o644)

	_, err := config.LoadSecrets(path)
	if err == nil {
		t.Fatal("LoadSecrets accepted a 0644 file, want error")
	}
	if !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("error %q does not name the fix %q", err, "chmod 600")
	}
}

func TestLoadSecretsDefaults(t *testing.T) {
	path := writeSecrets(t, "OPENROUTER_API_KEY=test-key\n", 0o600)

	s, err := config.LoadSecrets(path)
	if err != nil {
		t.Fatalf("LoadSecrets: %v", err)
	}
	want := config.Secrets{
		OpenRouterAPIKey: "test-key",
		IMAPAddr:         "imap.gmail.com:993",
		SMTPAddr:         "smtp.gmail.com:587",
	}
	if s != want {
		t.Errorf("LoadSecrets = %+v, want %+v", s, want)
	}
}

func TestLoadSecretsParsesEveryKeyIgnoringCommentsAndBlankLines(t *testing.T) {
	content := `# outreach secrets

OPENROUTER_API_KEY=test-key
EMAIL_ADDRESS=hello@example.com
  EMAIL_LOGIN = owner@example.com
EMAIL_APP_PASSWORD=pass=with=equals
IMAP_ADDR=imap.example.com:993
SMTP_ADDR=smtp.example.com:587
`
	path := writeSecrets(t, content, 0o600)

	s, err := config.LoadSecrets(path)
	if err != nil {
		t.Fatalf("LoadSecrets: %v", err)
	}
	want := config.Secrets{
		OpenRouterAPIKey: "test-key",
		EmailAddress:     "hello@example.com",
		EmailLogin:       "owner@example.com",
		EmailAppPassword: "pass=with=equals",
		IMAPAddr:         "imap.example.com:993",
		SMTPAddr:         "smtp.example.com:587",
	}
	if s != want {
		t.Errorf("LoadSecrets = %+v, want %+v", s, want)
	}
}

func TestLoadSecretsRejectsLineWithoutEquals(t *testing.T) {
	path := writeSecrets(t, "OPENROUTER_API_KEY\n", 0o600)

	if _, err := config.LoadSecrets(path); err == nil {
		t.Fatal("LoadSecrets accepted a line without '=', want error")
	}
}
