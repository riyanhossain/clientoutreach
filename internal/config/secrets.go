package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// Secrets holds the credentials read from secrets.env.
type Secrets struct{ OpenRouterAPIKey, EmailAddress, EmailLogin, EmailAppPassword, IMAPAddr, SMTPAddr string }

// LoadSecrets parses KEY=value lines from path, ignoring blank lines and #
// comments. A missing file is not an error and missing keys are empty, except
// IMAP_ADDR and SMTP_ADDR, which default to Gmail's servers.
func LoadSecrets(path string) (Secrets, error) {
	s := Secrets{IMAPAddr: "imap.gmail.com:993", SMTPAddr: "smtp.gmail.com:587"}

	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return Secrets{}, fmt.Errorf("opening secrets file: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return Secrets{}, fmt.Errorf("checking secrets file: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return Secrets{}, fmt.Errorf("secrets file %s has mode %o and is open to group or others; run: chmod 600 %s", path, info.Mode().Perm(), path)
	}

	fields := map[string]*string{
		"OPENROUTER_API_KEY": &s.OpenRouterAPIKey,
		"EMAIL_ADDRESS":      &s.EmailAddress,
		"EMAIL_LOGIN":        &s.EmailLogin,
		"EMAIL_APP_PASSWORD": &s.EmailAppPassword,
		"IMAP_ADDR":          &s.IMAPAddr,
		"SMTP_ADDR":          &s.SMTPAddr,
	}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return Secrets{}, fmt.Errorf("secrets file %s line %d: want KEY=value", path, n)
		}
		if field, known := fields[strings.TrimSpace(key)]; known {
			*field = strings.TrimSpace(value)
		}
	}
	if err := sc.Err(); err != nil {
		return Secrets{}, fmt.Errorf("reading secrets file: %w", err)
	}
	return s, nil
}
