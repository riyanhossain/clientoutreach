package publish

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	envFileName    = "postiz.env"
	maxSecretBytes = 4096

	mastodonSetAtPrefix = "# mastodon_set_at="
	linkedinSetAtPrefix = "# linkedin_set_at="
)

type envData struct {
	mastodonURL          string
	mastodonClientID     string
	mastodonClientSecret string
	mastodonSetAt        time.Time

	linkedinClientID     string
	linkedinClientSecret string
	linkedinSetAt        time.Time
}

func (e envData) hasMastodon() bool {
	return e.mastodonURL != "" && e.mastodonClientID != "" && e.mastodonClientSecret != ""
}

func (e envData) hasLinkedIn() bool {
	return e.linkedinClientID != "" && e.linkedinClientSecret != ""
}

func (e envData) networkStates() []NetworkState {
	masto := NetworkState{Name: "mastodon"}
	if e.hasMastodon() {
		masto.Set = true
		masto.Server = e.mastodonURL
		masto.SetAt = e.mastodonSetAt
	}
	li := NetworkState{Name: "linkedin"}
	if e.hasLinkedIn() {
		li.Set = true
		li.SetAt = e.linkedinSetAt
	}
	return []NetworkState{masto, li}
}

// readEnv loads postiz.env from dir. A missing file returns an empty envData.
// No error ever quotes file contents (invariant R5-6).
func readEnv(dir string) (envData, error) {
	path := filepath.Join(dir, envFileName)
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return envData{}, nil
	}
	if err != nil {
		return envData{}, fmt.Errorf("opening publishing settings: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return envData{}, fmt.Errorf("checking publishing settings: %w", err)
	}

	var data envData
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parseEnvLine(&data, strings.TrimRight(sc.Text(), "\r"))
	}
	if err := sc.Err(); err != nil {
		return envData{}, errors.New("reading publishing settings failed")
	}
	modTime := info.ModTime().UTC()
	if data.hasMastodon() && data.mastodonSetAt.IsZero() {
		data.mastodonSetAt = modTime
	}
	if data.hasLinkedIn() && data.linkedinSetAt.IsZero() {
		data.linkedinSetAt = modTime
	}
	return data, nil
}

func parseEnvLine(data *envData, line string) {
	if line == "" {
		return
	}
	if ts, ok := strings.CutPrefix(line, mastodonSetAtPrefix); ok {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(ts)); err == nil {
			data.mastodonSetAt = t.UTC()
		}
		return
	}
	if ts, ok := strings.CutPrefix(line, linkedinSetAtPrefix); ok {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(ts)); err == nil {
			data.linkedinSetAt = t.UTC()
		}
		return
	}
	if strings.HasPrefix(line, "#") {
		return
	}
	key, raw, ok := strings.Cut(line, "=")
	if !ok {
		return
	}
	val := unquoteEnvValue(raw)
	switch key {
	case "MASTODON_URL":
		data.mastodonURL = val
	case "MASTODON_CLIENT_ID":
		data.mastodonClientID = val
	case "MASTODON_CLIENT_SECRET":
		data.mastodonClientSecret = val
	case "LINKEDIN_CLIENT_ID":
		data.linkedinClientID = val
	case "LINKEDIN_CLIENT_SECRET":
		data.linkedinClientSecret = val
	}
}

// writeEnv writes postiz.env atomically with mode 0600 so only the fleet
// (owner) and Postiz (root with DAC_OVERRIDE mounting /config:ro) can read it.
func writeEnv(dir string, data envData) (err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating publishing directory: %w", err)
	}
	var b strings.Builder
	if data.hasMastodon() {
		if !data.mastodonSetAt.IsZero() {
			b.WriteString(mastodonSetAtPrefix)
			b.WriteString(data.mastodonSetAt.UTC().Format(time.RFC3339))
			b.WriteByte('\n')
		}
		b.WriteString(formatEnvLine("MASTODON_URL", data.mastodonURL))
		b.WriteByte('\n')
		b.WriteString(formatEnvLine("MASTODON_CLIENT_ID", data.mastodonClientID))
		b.WriteByte('\n')
		b.WriteString(formatEnvLine("MASTODON_CLIENT_SECRET", data.mastodonClientSecret))
		b.WriteByte('\n')
	}
	if data.hasLinkedIn() {
		if !data.linkedinSetAt.IsZero() {
			b.WriteString(linkedinSetAtPrefix)
			b.WriteString(data.linkedinSetAt.UTC().Format(time.RFC3339))
			b.WriteByte('\n')
		}
		b.WriteString(formatEnvLine("LINKEDIN_CLIENT_ID", data.linkedinClientID))
		b.WriteByte('\n')
		b.WriteString(formatEnvLine("LINKEDIN_CLIENT_SECRET", data.linkedinClientSecret))
		b.WriteByte('\n')
	}

	tmp, err := os.CreateTemp(dir, ".postiz.env-*.tmp")
	if err != nil {
		return fmt.Errorf("writing publishing settings: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(0o600); err != nil {
		return fmt.Errorf("setting permissions on publishing settings: %w", err)
	}
	if _, err = tmp.WriteString(b.String()); err != nil {
		return fmt.Errorf("writing publishing settings: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("syncing publishing settings: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("closing publishing settings: %w", err)
	}
	if err = os.Rename(tmp.Name(), filepath.Join(dir, envFileName)); err != nil {
		return fmt.Errorf("replacing publishing settings: %w", err)
	}
	return nil
}

// validateCredentials checks client ID and secret without ever quoting them
// in returned errors (invariant R5-6).
func validateCredentials(network, id, secret string) (string, string, error) {
	if err := checkCredential(network, "client ID", id); err != nil {
		return "", "", err
	}
	if err := checkCredential(network, "client secret", secret); err != nil {
		return "", "", err
	}
	return strings.TrimSpace(id), strings.TrimSpace(secret), nil
}

func checkCredential(network, field, val string) error {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return fmt.Errorf("setting %s: %s is required", network, field)
	}
	if len(trimmed) > maxSecretBytes || !utf8.ValidString(trimmed) {
		return fmt.Errorf("setting %s: %s is invalid", network, field)
	}
	if strings.ContainsAny(val, "\r\n\x00") {
		return fmt.Errorf("setting %s: %s contains invalid control characters", network, field)
	}
	return nil
}

// formatEnvLine formats KEY=VAL safely for POSIX sh sourcing (`. /config/postiz.env`).
// Values with only safe ASCII tokens stay unquoted; anything else is single-quoted.
func formatEnvLine(key, val string) string {
	if isSimpleEnvValue(val) {
		return key + "=" + val
	}
	return key + "='" + strings.ReplaceAll(val, "'", `'\''`) + "'"
}

func isSimpleEnvValue(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == ':' || c == '/' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func unquoteEnvValue(raw string) string {
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		return strings.ReplaceAll(raw[1:len(raw)-1], `'\''`, `'`)
	}
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		return raw[1 : len(raw)-1]
	}
	return raw
}
