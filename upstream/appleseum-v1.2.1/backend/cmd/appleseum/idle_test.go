package main

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestIdlePollIntervalBounds(t *testing.T) {
	if got := idlePollInterval(0); got != 0 {
		t.Fatalf("idlePollInterval(0) = %s, want 0", got)
	}
	if got := idlePollInterval(40 * time.Millisecond); got != minIdlePollInterval {
		t.Fatalf("idlePollInterval(40ms) = %s, want %s", got, minIdlePollInterval)
	}
	if got := idlePollInterval(5 * time.Minute); got != maxIdlePollInterval {
		t.Fatalf("idlePollInterval(5m) = %s, want %s", got, maxIdlePollInterval)
	}
	if got := idlePollInterval(4 * time.Second); got != time.Second {
		t.Fatalf("idlePollInterval(4s) = %s, want 1s", got)
	}
}

func TestWatchIdleDisabledAndCanceled(t *testing.T) {
	if ch := watchIdle(context.Background(), 0, 10*time.Millisecond, nil, time.Now); ch != nil {
		t.Fatal("watchIdle with 0 timeout must return nil")
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := watchIdle(ctx, time.Hour, 5*time.Millisecond, func(context.Context) (time.Time, bool) {
		return time.Time{}, true
	}, time.Now)
	cancel()
	select {
	case <-ch:
		t.Fatal("watchIdle must not fire after context cancel")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestWatchIdleRespectsBusyAndActivityTimestamp(t *testing.T) {
	var (
		mu       sync.Mutex
		current  = time.Unix(1_000, 0)
		idle     = false
		lastHttp = current
	)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		current = current.Add(10 * time.Second)
		return current
	}
	check := func(context.Context) (time.Time, bool) {
		mu.Lock()
		defer mu.Unlock()
		return lastHttp, idle
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch := watchIdle(ctx, 30*time.Second, 2*time.Millisecond, check, now)

	// While busy, it must not expire even across multiple ticks.
	time.Sleep(25 * time.Millisecond)
	select {
	case <-ch:
		t.Fatal("watchIdle expired while busy")
	default:
	}

	// Mark idle, then keep bumping lastHttp once to verify reset.
	mu.Lock()
	idle = true
	lastHttp = current
	mu.Unlock()
	time.Sleep(5 * time.Millisecond)
	mu.Lock()
	lastHttp = current.Add(15 * time.Second)
	mu.Unlock()

	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("watchIdle did not expire after becoming idle")
	}
}
