package main

import (
	"context"
	"time"
)

const (
	minIdlePollInterval = 100 * time.Millisecond
	maxIdlePollInterval = 5 * time.Second
)

func idlePollInterval(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return 0
	}
	interval := timeout / 4
	if interval < minIdlePollInterval {
		return minIdlePollInterval
	}
	if interval > maxIdlePollInterval {
		return maxIdlePollInterval
	}
	return interval
}

func watchIdle(ctx context.Context, timeout, interval time.Duration, check func(context.Context) (time.Time, bool), now func() time.Time) <-chan struct{} {
	if timeout <= 0 {
		return nil
	}
	if interval <= 0 {
		interval = idlePollInterval(timeout)
	}
	if now == nil {
		now = time.Now
	}
	expired := make(chan struct{})
	lastBusy := now()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				since, idle := check(ctx)
				current := now()
				if !idle {
					lastBusy = current
					continue
				}
				last := lastBusy
				if since.After(last) {
					last = since
				}
				if current.Sub(last) >= timeout {
					close(expired)
					return
				}
			}
		}
	}()
	return expired
}
