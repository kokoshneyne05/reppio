package sharing

import (
	"slices"
	"testing"
	"time"
)

func TestActivityTouchAndExpired(t *testing.T) {
	current := time.Date(2_026, 12, 13, 0, 0, 0, 0, time.UTC)
	act := &Activity{now: func() time.Time { return current }}
	timeout := 30 * time.Minute

	act.Touch("s1")
	act.Touch("")
	current = current.Add(29*time.Minute + 59*time.Second)
	if got := act.Expired(timeout); len(got) != 0 {
		t.Fatalf("expected no expired shares before timeout, got %v", got)
	}

	current = current.Add(time.Second)
	if got := act.Expired(timeout); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("expected [s1] expired at timeout, got %v", got)
	}

	act.Touch("s1")
	if got := act.Expired(timeout); len(got) != 0 {
		t.Fatalf("expected Touch to reset expiry, got %v", got)
	}
}

func TestActivityBeginProtectsActiveDelivery(t *testing.T) {
	current := time.Date(2_026, 12, 13, 0, 0, 0, 0, time.UTC)
	act := &Activity{now: func() time.Time { return current }}
	timeout := 30 * time.Minute

	finish := act.Begin("s1")
	current = current.Add(45 * time.Minute)
	if got := act.Expired(timeout); len(got) != 0 {
		t.Fatalf("expected active delivery not to expire, got %v", got)
	}

	finish()
	finish() // idempotent
	if got := act.Expired(timeout); len(got) != 0 {
		t.Fatalf("expected completion time to reset idle timer, got %v", got)
	}

	current = current.Add(30 * time.Minute)
	if got := act.Expired(timeout); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("expected [s1] expired 30m after completion, got %v", got)
	}
}

func TestActivityForgetAndForgetIdle(t *testing.T) {
	current := time.Date(2_026, 12, 13, 0, 0, 0, 0, time.UTC)
	act := &Activity{now: func() time.Time { return current }}
	timeout := 30 * time.Minute

	act.Touch("s1")
	act.Touch("s2")
	act.Touch("s3")
	current = current.Add(31 * time.Minute)

	// Simulate s2 becoming active again concurrently before ForgetIdle runs.
	finishS2 := act.Begin("s2")
	defer finishS2()
	// Simulate s3 getting touched concurrently before ForgetIdle runs.
	act.Touch("s3")

	act.ForgetIdle([]string{"s1", "s2", "s3"}, timeout)

	if _, ok := act.shares["s1"]; ok {
		t.Fatal("expected s1 to be forgotten")
	}
	if _, ok := act.shares["s2"]; !ok {
		t.Fatal("expected active s2 to remain tracked")
	}
	if _, ok := act.shares["s3"]; !ok {
		t.Fatal("expected refreshed s3 to remain tracked")
	}

	act.Forget("s2", "s3")
	if len(act.shares) != 0 {
		t.Fatalf("expected all shares forgotten, got %d", len(act.shares))
	}
}
