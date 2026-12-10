package auth_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/auth"
)

func TestWrongEmailAndWrongPasswordLookTheSame(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()
	withOwner(t, s)

	// Each attempt comes from its own address, so throttling stays out of it.
	attempt := func(i int, email, password string) (time.Duration, error) {
		began := time.Now()
		_, err := s.SignIn(ctx, email, password, fmt.Sprintf("192.0.2.%d", i))
		return time.Since(began), err
	}
	// The fastest of a few runs drops pauses the machine adds.
	fastestEmail, fastestPassword := time.Hour, time.Hour
	var emailErr, passwordErr error
	for i := range 3 {
		var d time.Duration
		d, emailErr = attempt(2*i, "someone@example.com", ownerPassword)
		fastestEmail = min(fastestEmail, d)
		d, passwordErr = attempt(2*i+1, ownerEmail, "not the password")
		fastestPassword = min(fastestPassword, d)
	}

	if !errors.Is(emailErr, auth.ErrBadCredentials) || !errors.Is(passwordErr, auth.ErrBadCredentials) {
		t.Fatalf("wrong email: %v; wrong password: %v; want ErrBadCredentials for both", emailErr, passwordErr)
	}
	if emailErr.Error() != passwordErr.Error() {
		t.Errorf("the errors differ: %q and %q", emailErr, passwordErr)
	}
	// Without the hash a wrong email answers in well under a millisecond.
	if fastestEmail < fastestPassword/2 {
		t.Errorf("a wrong email took %v and a wrong password %v: the time tells them apart", fastestEmail, fastestPassword)
	}

	empty, _ := newService(t, auth.Config{})
	if _, err := empty.SignIn(ctx, ownerEmail, ownerPassword, clientAddr); !errors.Is(err, auth.ErrBadCredentials) {
		t.Errorf("SignIn before any owner exists = %v, want ErrBadCredentials", err)
	}
}

func TestFifthFailureThrottlesThatAddressFor15Minutes(t *testing.T) {
	t.Parallel()
	s, clk := newService(t, auth.Config{})
	ctx := context.Background()
	withOwner(t, s)

	// Five failures spread over eight minutes, so the first is long gone from
	// any 15-minute window before the lock ends.
	for i := range 5 {
		if i > 0 {
			clk.Advance(2 * time.Minute)
		}
		if _, err := s.SignIn(ctx, ownerEmail, "not the password", clientAddr); !errors.Is(err, auth.ErrBadCredentials) {
			t.Fatalf("failure %d = %v, want ErrBadCredentials", i+1, err)
		}
	}

	if _, err := s.SignIn(ctx, ownerEmail, ownerPassword, clientAddr); !errors.Is(err, auth.ErrThrottled) {
		t.Fatalf("SignIn after the fifth failure = %v, want ErrThrottled", err)
	}
	if _, err := s.SignIn(ctx, ownerEmail, ownerPassword, otherAddr); err != nil {
		t.Fatalf("SignIn from another address: %v", err)
	}
	clk.Advance(15*time.Minute - time.Millisecond)
	if _, err := s.SignIn(ctx, ownerEmail, ownerPassword, clientAddr); !errors.Is(err, auth.ErrThrottled) {
		t.Fatalf("SignIn just under 15 minutes after the fifth failure = %v, want ErrThrottled", err)
	}
	clk.Advance(time.Millisecond)
	if _, err := s.SignIn(ctx, ownerEmail, ownerPassword, clientAddr); err != nil {
		t.Errorf("SignIn 15 minutes after the fifth failure: %v", err)
	}
}

func TestSuccessClearsThatAddressFailures(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()
	withOwner(t, s)

	for range 4 {
		if _, err := s.SignIn(ctx, ownerEmail, "not the password", clientAddr); !errors.Is(err, auth.ErrBadCredentials) {
			t.Fatalf("SignIn = %v, want ErrBadCredentials", err)
		}
	}
	if _, err := s.SignIn(ctx, ownerEmail, ownerPassword, clientAddr); err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	// Uncleared, this would be the fifth failure and lock the next attempt.
	if _, err := s.SignIn(ctx, ownerEmail, "not the password", clientAddr); !errors.Is(err, auth.ErrBadCredentials) {
		t.Fatalf("SignIn = %v, want ErrBadCredentials", err)
	}
	if _, err := s.SignIn(ctx, ownerEmail, ownerPassword, clientAddr); err != nil {
		t.Errorf("SignIn after a success and one failure: %v", err)
	}
}

func TestParallelGuessesAreThrottledToo(t *testing.T) {
	t.Parallel()
	s, _ := newService(t, auth.Config{})
	ctx := context.Background()
	withOwner(t, s)

	var wg sync.WaitGroup
	errs := make([]error, 10)
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.SignIn(ctx, ownerEmail, "not the password", clientAddr) })
	}
	wg.Wait()

	var failed, throttled int
	for _, err := range errs {
		switch {
		case errors.Is(err, auth.ErrBadCredentials):
			failed++
		case errors.Is(err, auth.ErrThrottled):
			throttled++
		default:
			t.Errorf("SignIn = %v", err)
		}
	}
	if failed != 5 || throttled != 5 {
		t.Errorf("%d guesses were checked and %d throttled, want 5 and 5", failed, throttled)
	}
}
