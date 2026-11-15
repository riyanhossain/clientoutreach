//go:build darwin

package notify

import "strings"

// maxBodyChars keeps the notification readable; the full text stays in the
// alerts table.
const maxBodyChars = 200

// show posts a macOS notification. Title and body can contain text from a
// lead, so they are escaped into AppleScript string literals, and the script
// is passed as one argv element rather than through a shell.
func show(run runner, title, body string) error {
	script := `display notification "` + quote(truncate(body, maxBodyChars)) +
		`" with title "` + quote(title) + `"`
	return run("osascript", "-e", script)
}

// quote escapes s for use inside an AppleScript string literal. Backslashes
// go first so the ones added for quotes are not doubled.
func quote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// truncate cuts s to at most max characters, never splitting one. It runs
// before quote so an escape sequence is never cut in half.
func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
