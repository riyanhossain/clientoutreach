package app_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/app"
	"github.com/riyanhossain/clientoutreach/internal/config"
)

func TestRunReturnsWhenContextCancelled(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{
		DataDir:     dir,
		DBPath:      filepath.Join(dir, "outreach.db"),
		SecretsPath: filepath.Join(dir, "secrets.env"),
		Addr:        "127.0.0.1:7878",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx, cfg) }()

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run returned %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not return within one second of cancellation")
	}
}
