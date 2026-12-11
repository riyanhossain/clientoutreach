package app

import (
	"path/filepath"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

func TestSystemBackupJobWritesTheAgentsCopy(t *testing.T) {
	cfg := testConfig(t)
	a, err := build(t.Context(), cfg, testOptions(clock.NewFake(t0)))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	t.Cleanup(func() { a.db.Close() })

	// A new daily schedule runs at once.
	if _, err := a.jobs.RunOnce(t.Context()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	copies, err := filepath.Glob(filepath.Join(cfg.DataDir, "backups", "outreach-*.db"))
	if err != nil || len(copies) != 1 {
		t.Errorf("copies %v (%v), want one in the agent's backups directory", copies, err)
	}
	if secrets, _ := filepath.Glob(filepath.Join(cfg.DataDir, "backups", "secrets*")); len(secrets) != 0 {
		t.Errorf("secrets were copied: %v", secrets)
	}
}
