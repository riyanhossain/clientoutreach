package api

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// with is body with key set to value, leaving body as it was.
func with(body map[string]any, key string, value any) map[string]any {
	out := maps.Clone(body)
	out[key] = value
	return out
}

func TestConnectionsNeverReturnASecret(t *testing.T) {
	var logged bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	f := newChannelsFixture(t)
	box := f.mail.AddMailbox("studio@example.com", "studio@example.com", knownPassword)
	f.postiz.AddAccount(knownToken, "bluesky", "@studio.example.com")
	model := map[string]any{"provider": "other", "base_url": f.provider.url(), "key": knownKey}
	mailbox := map[string]any{"way": "other", "address": box.Address, "login": box.Login, "password": knownPassword,
		"imap_addr": box.IMAPAddr, "smtp_addr": box.SMTPAddr}
	publishing := map[string]any{"key": knownToken, "posts_per_week": 3, "networks": []string{"bluesky"}}
	for _, save := range []struct {
		path string
		body map[string]any
	}{{"/connections/model", model}, {"/connections/mailboxes", mailbox}, {"/connections/publishing", publishing}} {
		if res := f.post(f.a, save.path, save.body); !res.OK {
			t.Fatalf("saving through %s: %+v", save.path, res)
		}
	}
	var v connectionsView
	f.get(f.a, "/connections", &v)
	if !v.Model.Key.Set || len(v.Mailboxes) != 1 || !v.Mailboxes[0].Password.Set || !v.Publishing.Key.Set {
		t.Fatalf("connections after saving all three = %+v, want each secret set", v)
	}

	// From here a provider echoes the key it is sent, and a sign-in fails.
	f.provider.refuse(http.StatusUnauthorized)
	requests := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/connections", nil},
		{http.MethodGet, "/channels", nil},
		{http.MethodPost, "/connections/model/test", model},
		{http.MethodPost, "/connections/model/test", with(model, "key", "")},
		{http.MethodPost, "/connections/model", with(model, "key", "")},
		{http.MethodPost, "/connections/mailboxes", with(mailbox, "test_only", true)},
		{http.MethodPost, "/connections/mailboxes", with(with(mailbox, "password", ""), "test_only", true)},
		{http.MethodPost, "/connections/mailboxes/1/test", nil},
		{http.MethodPost, "/connections/publishing/test", publishing},
		{http.MethodPost, "/connections/publishing/test", with(publishing, "key", "")},
		{http.MethodPost, "/connections/publishing", with(publishing, "key", "")},
		{http.MethodPost, "/channels/email/test", nil},
		{http.MethodPost, "/channels/email/resume", nil},
		{http.MethodPost, "/channels/bluesky/resume", nil},
	}
	f.mail.RejectLogin()
	var bodies []string
	for _, r := range requests {
		bodies = append(bodies, f.do(r.method, f.a, r.path, r.body).Body.String())
	}
	for i, body := range append(bodies, logged.String()) {
		for _, secret := range []string{knownKey, knownPassword, knownToken} {
			if strings.Contains(body, secret) {
				t.Errorf("answer %d (or the log, last) carries a stored secret: %s", i, body)
			}
		}
	}
}

// TestApiNeverReadsSecretsStore type-checks every non-test file of the
// package: no handler may read a stored value, only whether one is set
// (R8-5). A kept secret is used only inside the channel package that keeps
// it: llm's ProbeKept, email.Channel.Test, postiz.KeptAccounts.
func TestApiNeverReadsSecretsStore(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("listing the package: %v", err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", e.Name(), err)
		}
		files = append(files, file)
	}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "gc", exportData(t))}
	if _, err := conf.Check("github.com/riyanhossain/clientoutreach/internal/api", fset, files, info); err != nil {
		t.Fatalf("type-checking the package: %v", err)
	}
	const get = "(*github.com/riyanhossain/clientoutreach/internal/secrets.Store).Get"
	for id, obj := range info.Uses {
		if fn, ok := obj.(*types.Func); ok && fn.FullName() == get {
			t.Errorf("%s reads a stored secret through %s; the API may ask only whether one is set",
				fset.Position(id.Pos()), get)
		}
	}
}

// exportData opens the compiled export data of each package this one
// depends on, found by one go list call. importer.Default alone looks only
// in GOROOT and GOPATH, not in the module.
func exportData(t *testing.T) func(path string) (io.ReadCloser, error) {
	t.Helper()
	out, err := exec.Command("go", "list", "-export", "-deps", "-f", "{{.ImportPath}} {{.Export}}", ".").Output()
	if err != nil {
		t.Fatalf("listing the export data: %v", err)
	}
	files := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, file, _ := strings.Cut(line, " ")
		files[path] = file
	}
	return func(path string) (io.ReadCloser, error) {
		if files[path] == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(files[path])
	}
}
