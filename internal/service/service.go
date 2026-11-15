// Package service installs, removes and inspects the launchd agent that
// starts outreach serve when the owner logs in.
package service

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

// label names the agent to launchd and is the plist's file name.
const label = "com.clientoutreach.outreach"

//go:embed launchd.plist.tmpl
var plistSource string

var plistTemplate = template.Must(template.New("plist").
	Funcs(template.FuncMap{"xml": xmlEscape}).Parse(plistSource))

// Runner runs launchctl with args and returns its combined output.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// Status is what launchd reports about the agent.
type Status struct{ Loaded, Running bool }

// Service manages the agent for one user, binary and data directory.
type Service struct {
	plistPath string
	binary    string
	dataDir   string
	domain    string // the user's GUI login domain, gui/<uid>
	run       Runner
}

// New returns a Service that writes its plist under home's
// Library/LaunchAgents, starts binary with OUTREACH_DATA_DIR set to dataDir,
// and loads it into uid's GUI domain through run.
func New(home, binary, dataDir string, uid int, run Runner) *Service {
	return &Service{
		plistPath: filepath.Join(home, "Library", "LaunchAgents", label+".plist"),
		binary:    binary,
		dataDir:   dataDir,
		domain:    fmt.Sprintf("gui/%d", uid),
		run:       run,
	}
}

// LogPath is the file launchd sends the agent's stdout and stderr to.
func (s *Service) LogPath() string { return filepath.Join(s.dataDir, "logs", "outreach.log") }

// Install writes the agent's plist and loads it, which starts outreach serve
// now and at every login.
func (s *Service) Install(ctx context.Context) error {
	plist, err := s.plist()
	if err != nil {
		return err
	}
	// launchd creates the log file but not its directory.
	if err := os.MkdirAll(filepath.Dir(s.LogPath()), 0o700); err != nil {
		return fmt.Errorf("creating log directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.plistPath), 0o755); err != nil {
		return fmt.Errorf("creating LaunchAgents directory: %w", err)
	}
	if err := os.WriteFile(s.plistPath, plist, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", s.plistPath, err)
	}
	if out, err := s.run(ctx, "bootstrap", s.domain, s.plistPath); err != nil {
		return fmt.Errorf("loading the agent (if it is already loaded, run uninstall first): %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// Uninstall unloads the agent if it is loaded, which stops outreach serve,
// and removes its plist.
func (s *Service) Uninstall(ctx context.Context) error {
	st, err := s.Status(ctx)
	if err != nil {
		return err
	}
	if st.Loaded {
		if out, err := s.run(ctx, "bootout", s.domain+"/"+label); err != nil {
			return fmt.Errorf("unloading the agent: %w: %s", err, bytes.TrimSpace(out))
		}
	}
	if err := os.Remove(s.plistPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing %s: %w", s.plistPath, err)
	}
	return nil
}

// Status reports whether the agent is loaded and whether it has a process.
// It reads launchctl list, whose PID, status and label columns are
// documented; launchctl print's output is documented as not stable.
func (s *Service) Status(ctx context.Context) (Status, error) {
	out, err := s.run(ctx, "list")
	if err != nil {
		return Status{}, fmt.Errorf("listing launchd jobs: %w: %s", err, bytes.TrimSpace(out))
	}
	for line := range strings.Lines(string(out)) {
		if f := strings.Fields(line); len(f) == 3 && f[2] == label {
			return Status{Loaded: true, Running: f[0] != "-"}, nil
		}
	}
	return Status{}, nil
}

// plist renders the agent's property list. It holds paths only; secrets
// stay in secrets.env, which serve reads itself.
func (s *Service) plist() ([]byte, error) {
	var b bytes.Buffer
	err := plistTemplate.Execute(&b, struct{ Label, Binary, DataDir, LogPath string }{
		Label: label, Binary: s.binary, DataDir: s.dataDir, LogPath: s.LogPath(),
	})
	if err != nil {
		return nil, fmt.Errorf("rendering plist: %w", err)
	}
	return b.Bytes(), nil
}

// xmlEscape makes s safe as XML character data, so a path containing & or <
// cannot break the plist.
func xmlEscape(s string) (string, error) {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return "", err
	}
	return b.String(), nil
}
