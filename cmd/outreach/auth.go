package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/term"

	"github.com/riyanhossain/clientoutreach/internal/auth"
	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/config"
)

// openAuth opens the auth database in the data directory serve uses.
func openAuth(ctx context.Context) (*auth.Service, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	return auth.Open(ctx, filepath.Join(cfg.DataDir, "auth.db"), clock.Real{},
		auth.Config{PublicURL: os.Getenv("OUTREACH_PUBLIC_URL")})
}

// setupLink prints a new one-time setup link while no owner account exists,
// and otherwise where to sign in (architecture-web §8).
func setupLink(ctx context.Context, out io.Writer) (err error) {
	s, err := openAuth(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()

	link, ok, err := s.SetupLink(ctx)
	if err != nil {
		return err
	}
	if !ok {
		_, err = fmt.Fprintf(out, "An owner account exists. Sign in at %s.\n", link)
		return err
	}
	_, err = fmt.Fprintln(out, link)
	return err
}

// resetPassword sets a new owner password, typed twice without echo, and ends
// every session (architecture-web §7). There is no reset email.
func resetPassword(ctx context.Context) (err error) {
	s, err := openAuth(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()

	ask := func(prompt string) ([]byte, error) {
		fmt.Fprint(os.Stderr, prompt)
		defer fmt.Fprintln(os.Stderr)
		return term.ReadPassword(int(os.Stdin.Fd()))
	}
	first, err := ask("New password (12 to 256 characters): ")
	if err != nil {
		return fmt.Errorf("reading the password: %w", err)
	}
	second, err := ask("The same password again: ")
	if err != nil {
		return fmt.Errorf("reading the password: %w", err)
	}
	if !bytes.Equal(first, second) {
		return errors.New("the two passwords differ; nothing was changed")
	}
	if err := s.ResetPassword(ctx, string(first)); err != nil {
		return err
	}
	fmt.Println("Password changed. Every browser is signed out; sign in again with the new password.")
	return nil
}
