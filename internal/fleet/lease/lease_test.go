package lease_test

import (
	"context"
	"errors"
	"regexp"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/fleet/lease"
)

var start = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

const env = 1

var errFromOperation = errors.New("operation result")

func noop(context.Context) error { return nil }

func acquire(t *testing.T, m *lease.Manager, env, holder int) lease.Lease {
	t.Helper()
	l, err := m.Acquire(env, holder)
	if err != nil {
		t.Fatalf("Acquire(%d, %d): %v", env, holder, err)
	}
	return l
}

func heldError(t *testing.T, err error) *lease.HeldError {
	t.Helper()
	var held *lease.HeldError
	if !errors.As(err, &held) {
		t.Fatalf("err = %v, want *lease.HeldError", err)
	}
	return held
}

// startOperation runs Do under l with an fn that blocks until finish is
// closed, and returns once that fn has started. result carries Do's return.
func startOperation(t *testing.T, m *lease.Manager, l lease.Lease) (finish chan struct{}, result chan error) {
	t.Helper()
	started := make(chan struct{})
	finish = make(chan struct{})
	result = make(chan error, 1)
	go func() {
		result <- m.Do(t.Context(), l.ID, l.Holder, func(context.Context) error {
			close(started)
			<-finish
			return errFromOperation
		})
	}()
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("Do returned %v without running the operation", err)
	}
	return finish, result
}

func TestOneHolderAtATime(t *testing.T) {
	m := lease.New(clock.NewFake(start))
	l := acquire(t, m, env, 1)
	if l.Env != env || l.Holder != 1 || !l.ExpiresAt.Equal(start.Add(2*time.Minute)) {
		t.Errorf("lease = %+v, want environment 1, holder 1, ending two minutes on", l)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(l.ID) {
		t.Errorf("lease id %q is not 16 bytes in hex", l.ID)
	}

	_, err := m.Acquire(env, 2)
	if held := heldError(t, err); held.Holder != 1 || !held.RetryAt.Equal(l.ExpiresAt) {
		t.Errorf("refusal = %+v, want holder 1 and RetryAt %v", held, l.ExpiresAt)
	}
	if cur, ok := m.Current(env); !ok || cur.ID != l.ID || cur.Holder != 1 {
		t.Errorf("Current = %+v, %v; want holder 1's lease", cur, ok)
	}

	m.Release(l.ID)
	acquire(t, m, env, 2)
}

func TestAskingAgainReplacesTheHoldersLease(t *testing.T) {
	m := lease.New(clock.NewFake(start))
	first := acquire(t, m, env, 1)
	second := acquire(t, m, env, 1)
	if second.ID == first.ID {
		t.Fatal("asking again returned the same lease id")
	}

	if err := m.Do(t.Context(), first.ID, 1, noop); !errors.Is(err, lease.ErrLost) {
		t.Errorf("Do under the replaced lease = %v, want ErrLost", err)
	}
	if err := m.Do(t.Context(), second.ID, 1, noop); err != nil {
		t.Errorf("Do under the new lease: %v", err)
	}
}

func TestExpiredLeaseIsLost(t *testing.T) {
	c := clock.NewFake(start)
	m := lease.New(c)
	l := acquire(t, m, env, 1)

	c.Advance(2*time.Minute - time.Nanosecond)
	if err := m.Do(t.Context(), l.ID, 1, noop); err != nil {
		t.Fatalf("Do just before the lease ends: %v", err)
	}

	c.Advance(time.Nanosecond)
	ran := false
	err := m.Do(t.Context(), l.ID, 1, func(context.Context) error { ran = true; return nil })
	if !errors.Is(err, lease.ErrLost) || ran {
		t.Errorf("Do under an expired lease = %v (ran %v), want ErrLost without running", err, ran)
	}
	if cur, ok := m.Current(env); ok {
		t.Errorf("Current = %+v after the lease ended", cur)
	}
	acquire(t, m, env, 2)
}

func TestDoRunsOnlyUnderTheHoldersCurrentLease(t *testing.T) {
	m := lease.New(clock.NewFake(start))
	l := acquire(t, m, env, 1)
	released := acquire(t, m, 2, 2)
	m.Release(released.ID)

	tests := []struct {
		name   string
		id     string
		holder int
	}{
		{"another holder", l.ID, 2},
		{"an unknown id", "00112233445566778899aabbccddeeff", 1},
		{"a released lease", released.ID, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ran := false
			err := m.Do(t.Context(), tt.id, tt.holder, func(context.Context) error { ran = true; return nil })
			if !errors.Is(err, lease.ErrLost) || ran {
				t.Errorf("Do = %v (ran %v), want ErrLost without running", err, ran)
			}
		})
	}
}

func TestDoRunsOneOperationPerEnvironment(t *testing.T) {
	m := lease.New(clock.NewFake(start))
	var inFlight, runs atomic.Int32
	var overlapped atomic.Bool
	fn := func(context.Context) error {
		if inFlight.Add(1) > 1 {
			overlapped.Store(true)
		}
		runtime.Gosched()
		runs.Add(1)
		inFlight.Add(-1)
		return nil
	}

	var holders sync.WaitGroup
	for holder := 1; holder <= 2; holder++ {
		holders.Go(func() {
			for range 100 {
				l, err := m.Acquire(env, holder)
				if err != nil {
					runtime.Gosched()
					continue
				}
				// Several operations under one lease at once, as a bot's
				// parallel requests would arrive.
				var ops sync.WaitGroup
				for range 4 {
					ops.Go(func() {
						if err := m.Do(t.Context(), l.ID, holder, fn); err != nil {
							t.Errorf("Do: %v", err)
						}
					})
				}
				ops.Wait()
				m.Release(l.ID)
			}
		})
	}
	holders.Wait()

	if overlapped.Load() {
		t.Error("two operations ran in one environment at once")
	}
	if runs.Load() == 0 {
		t.Error("no operation ran")
	}
}

func TestDoStopsWaitingWhenItsContextEnds(t *testing.T) {
	m := lease.New(clock.NewFake(start))
	l := acquire(t, m, env, 1)
	finish, result := startOperation(t, m, l)
	defer func() { close(finish); <-result }()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	ran := false
	err := m.Do(ctx, l.ID, 1, func(context.Context) error { ran = true; return nil })
	if !errors.Is(err, context.Canceled) || ran {
		t.Errorf("Do while another operation runs = %v (ran %v), want context.Canceled without running", err, ran)
	}
}

func TestNoLeaseWhileAnOperationRuns(t *testing.T) {
	c := clock.NewFake(start)
	m := lease.New(c)
	l := acquire(t, m, env, 1)
	finish, result := startOperation(t, m, l)

	_, err := m.Acquire(env, 2)
	if held := heldError(t, err); held.Holder != 1 || !held.RetryAt.Equal(l.ExpiresAt) {
		t.Errorf("refusal = %+v, want holder 1 and RetryAt %v", held, l.ExpiresAt)
	}

	c.Advance(3 * time.Minute)
	for _, holder := range []int{1, 2} {
		if _, err := m.Acquire(env, holder); heldError(t, err).Holder != 1 {
			t.Errorf("holder %d's refusal after the lease's end names holder %d, want 1", holder, heldError(t, err).Holder)
		}
	}
	m.Release(l.ID)
	if _, err := m.Acquire(env, 2); heldError(t, err).Holder != 1 {
		t.Errorf("refusal after release names holder %d, want 1", heldError(t, err).Holder)
	}

	close(finish)
	if err := <-result; !errors.Is(err, errFromOperation) {
		t.Fatalf("Do = %v, want the operation's own result", err)
	}
	acquire(t, m, env, 2)
}

func TestOwnerWaitsForTheOperationThenHolds(t *testing.T) {
	c := clock.NewFake(start)
	m := lease.New(c)
	l := acquire(t, m, env, 1)
	finish, result := startOperation(t, m, l)

	var release func()
	owned := make(chan error, 1)
	go func() {
		var err error
		release, err = m.Owner(t.Context(), env)
		owned <- err
	}()
	// The owner comes first: bots are refused from the moment it asks.
	for {
		var held *lease.HeldError
		if _, err := m.Acquire(env, 2); errors.As(err, &held) && held.Holder == 0 {
			break
		}
		runtime.Gosched()
	}
	select {
	case <-owned:
		t.Fatal("Owner returned while the operation ran")
	default:
	}

	close(finish)
	if err := <-result; !errors.Is(err, errFromOperation) {
		t.Fatalf("Do = %v, want the operation to run to its end", err)
	}
	if err := <-owned; err != nil {
		t.Fatalf("Owner: %v", err)
	}
	if cur, ok := m.Current(env); !ok || cur.Holder != 0 {
		t.Errorf("Current = %+v, %v; want the owner, holder 0", cur, ok)
	}

	if err := m.Do(t.Context(), l.ID, 1, noop); !errors.Is(err, lease.ErrLost) {
		t.Errorf("Do under the bot's lease while the owner holds = %v, want ErrLost", err)
	}
	c.Advance(time.Minute)
	_, err := m.Acquire(env, 2)
	if held := heldError(t, err); held.Holder != 0 || !held.RetryAt.Equal(start.Add(6*time.Minute)) {
		t.Errorf("refusal = %+v, want holder 0 and RetryAt five minutes on", held)
	}

	release()
	acquire(t, m, env, 2)
}

func TestOwnerStopsWaitingWhenItsContextEnds(t *testing.T) {
	m := lease.New(clock.NewFake(start))
	l := acquire(t, m, env, 1)
	finish, result := startOperation(t, m, l)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Owner(ctx, env); !errors.Is(err, context.Canceled) {
		t.Fatalf("Owner while an operation runs, with an ended context = %v, want context.Canceled", err)
	}

	close(finish)
	<-result
	// The owner gave up, so it holds nothing.
	acquire(t, m, env, 2)
}

func TestReleaseIsIdempotent(t *testing.T) {
	m := lease.New(clock.NewFake(start))
	first := acquire(t, m, env, 1)
	m.Release(first.ID)
	second := acquire(t, m, env, 2)
	m.Release(first.ID)
	m.Release("00112233445566778899aabbccddeeff")
	if cur, ok := m.Current(env); !ok || cur.ID != second.ID {
		t.Fatalf("Current = %+v, %v; a repeated release ended holder 2's lease", cur, ok)
	}
	m.Release(second.ID)

	// The owner's view and sign-in check can hold the environment together.
	releaseView, err := m.Owner(t.Context(), env)
	if err != nil {
		t.Fatalf("Owner: %v", err)
	}
	releaseCheck, err := m.Owner(t.Context(), env)
	if err != nil {
		t.Fatalf("Owner: %v", err)
	}
	releaseView()
	releaseView()
	if _, err := m.Acquire(env, 1); heldError(t, err).Holder != 0 {
		t.Errorf("refusal names holder %d, want the owner's remaining hold", heldError(t, err).Holder)
	}
	releaseCheck()
	acquire(t, m, env, 1)
}

func TestEnvironmentsAreIndependent(t *testing.T) {
	m := lease.New(clock.NewFake(start))
	one := acquire(t, m, 1, 1)
	two := acquire(t, m, 2, 2)
	finish, result := startOperation(t, m, one)

	if err := m.Do(t.Context(), two.ID, 2, noop); err != nil {
		t.Errorf("Do in environment 2 while environment 1 runs: %v", err)
	}
	// With an ended context, Owner fails if it waits on environment 1's operation.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	release, err := m.Owner(ctx, 2)
	if err != nil {
		t.Fatalf("Owner of environment 2: %v", err)
	}
	defer release()

	close(finish)
	<-result
	if cur, ok := m.Current(1); !ok || cur.ID != one.ID {
		t.Errorf("Current(1) = %+v, %v; want holder 1's lease untouched", cur, ok)
	}
	if _, err := m.Acquire(1, 2); heldError(t, err).Holder != 1 {
		t.Errorf("refusal in environment 1 names holder %d, want 1", heldError(t, err).Holder)
	}
}
