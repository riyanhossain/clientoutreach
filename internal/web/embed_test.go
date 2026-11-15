package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// comments matches HTML comments and /* */ comments, which also covers
// template comments ({{/* */}}).
var comments = regexp.MustCompile(`(?s)<!--.*?-->|/\*.*?\*/`)

// The dashboard must not make the browser contact anything but this server,
// so nothing a page loads may name an absolute URL.
func TestTemplatesReferenceNoExternalURLs(t *testing.T) {
	scanned := 0
	for _, fsys := range []fs.FS{templateFS, staticFS} {
		err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(fsys, path)
			if err != nil {
				return err
			}
			scanned++
			text := comments.ReplaceAllString(string(b), "")
			for _, scheme := range []string{"http://", "https://"} {
				if i := strings.Index(text, scheme); i >= 0 {
					t.Errorf("%s names an external URL: %q", path, text[i:min(len(text), i+60)])
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walking embedded files: %v", err)
		}
	}
	if scanned < 6 { // base, system, costs, app.css, htmx, two fonts
		t.Errorf("scanned %d embedded files, want every template and static file", scanned)
	}
}
