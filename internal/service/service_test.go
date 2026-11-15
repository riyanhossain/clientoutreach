package service

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// fakeLaunchctl records each call and answers "list" with list.
type fakeLaunchctl struct {
	calls [][]string
	list  string
}

func (f *fakeLaunchctl) run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	if args[0] == "list" {
		return []byte(f.list), nil
	}
	return nil, nil
}

const (
	listRunning    = "PID\tStatus\tLabel\n123\t0\tcom.example.other\n4567\t0\tcom.clientoutreach.outreach\n"
	listNotRunning = "PID\tStatus\tLabel\n-\t78\tcom.clientoutreach.outreach\n"
	listAbsent     = "PID\tStatus\tLabel\n123\t0\tcom.example.other\n"
)

func TestPlistMatchesGolden(t *testing.T) {
	s := New("/Users/example", "/Users/example/Apps & Tools/outreach", "/Users/example/Out & Reach", 501, nil)

	got, err := s.plist()
	if err != nil {
		t.Fatalf("plist: %v", err)
	}

	want, err := os.ReadFile(filepath.Join("testdata", "outreach.plist"))
	if err != nil {
		t.Fatalf("reading golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("plist differs from testdata/outreach.plist:\n%s", got)
	}
}

func TestInstallCallsLaunchctlWithExpectedArguments(t *testing.T) {
	home, dataDir := t.TempDir(), t.TempDir()
	fake := &fakeLaunchctl{}
	s := New(home, "/Users/example/bin/outreach", dataDir, 501, fake.run)

	if err := s.Install(t.Context()); err != nil {
		t.Fatalf("Install: %v", err)
	}

	plistPath := filepath.Join(home, "Library", "LaunchAgents", "com.clientoutreach.outreach.plist")
	want := [][]string{{"bootstrap", "gui/501", plistPath}}
	if !slices.EqualFunc(fake.calls, want, slices.Equal) {
		t.Errorf("launchctl calls = %q, want %q", fake.calls, want)
	}
	written, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("reading installed plist: %v", err)
	}
	if rendered, _ := s.plist(); !bytes.Equal(written, rendered) {
		t.Error("installed plist differs from the rendered one")
	}
	if info, err := os.Stat(filepath.Join(dataDir, "logs")); err != nil || !info.IsDir() {
		t.Errorf("logs directory was not created: %v", err)
	}
}

func TestStatusReadsLaunchctlList(t *testing.T) {
	for _, tc := range []struct {
		name string
		list string
		want Status
	}{
		{"running", listRunning, Status{Loaded: true, Running: true}},
		{"loaded but not running", listNotRunning, Status{Loaded: true}},
		{"not loaded", listAbsent, Status{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeLaunchctl{list: tc.list}
			s := New(t.TempDir(), "/Users/example/bin/outreach", t.TempDir(), 501, fake.run)

			got, err := s.Status(t.Context())
			if err != nil {
				t.Fatalf("Status: %v", err)
			}
			if got != tc.want {
				t.Errorf("Status = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestUninstallUnloadsAgentAndRemovesPlist(t *testing.T) {
	for _, tc := range []struct {
		name      string
		list      string
		wantCalls [][]string
	}{
		{"loaded", listRunning, [][]string{{"list"}, {"bootout", "gui/501/com.clientoutreach.outreach"}}},
		{"not loaded", listAbsent, [][]string{{"list"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			fake := &fakeLaunchctl{}
			s := New(home, "/Users/example/bin/outreach", t.TempDir(), 501, fake.run)
			if err := s.Install(t.Context()); err != nil {
				t.Fatalf("Install: %v", err)
			}
			fake.calls, fake.list = nil, tc.list

			if err := s.Uninstall(t.Context()); err != nil {
				t.Fatalf("Uninstall: %v", err)
			}

			if !slices.EqualFunc(fake.calls, tc.wantCalls, slices.Equal) {
				t.Errorf("launchctl calls = %q, want %q", fake.calls, tc.wantCalls)
			}
			plistPath := filepath.Join(home, "Library", "LaunchAgents", "com.clientoutreach.outreach.plist")
			if _, err := os.Stat(plistPath); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("plist still present after Uninstall: %v", err)
			}
		})
	}
}

func TestInstallReportsLaunchctlFailure(t *testing.T) {
	failing := func(context.Context, ...string) ([]byte, error) {
		return []byte("Bootstrap failed: 5: Input/output error\n"), errors.New("exit status 5")
	}
	s := New(t.TempDir(), "/Users/example/bin/outreach", t.TempDir(), 501, failing)

	err := s.Install(t.Context())

	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("Bootstrap failed: 5")) {
		t.Fatalf("Install returned %v, want an error carrying launchctl's output", err)
	}
}
