package sharing

import (
	"sync"
	"time"
)

const (
	PublicShareIdleTimeout   = 30 * time.Minute
	PublicShareSweepInterval = time.Minute
)

type shareActivity struct {
	inFlight   int
	lastActive time.Time
}

// Activity tracks in-flight delivery requests and last device activity per share.
type Activity struct {
	mu     sync.Mutex
	now    func() time.Time
	shares map[string]*shareActivity
}

func (a *Activity) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *Activity) entryLocked(shareId string) *shareActivity {
	if a.shares == nil {
		a.shares = make(map[string]*shareActivity)
	}
	entry := a.shares[shareId]
	if entry == nil {
		entry = &shareActivity{}
		a.shares[shareId] = entry
	}
	return entry
}

func isIdle(entry *shareActivity, now time.Time, timeout time.Duration) bool {
	return entry != nil && entry.inFlight == 0 && now.Sub(entry.lastActive) >= timeout
}

// Touch records device or creation activity for shareId.
func (a *Activity) Touch(shareId string) {
	if shareId == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entryLocked(shareId).lastActive = a.clock()
}

// Begin marks an active delivery request for shareId and returns an idempotent finish callback.
func (a *Activity) Begin(shareId string) func() {
	if shareId == "" {
		return func() {}
	}
	a.mu.Lock()
	entry := a.entryLocked(shareId)
	entry.inFlight++
	entry.lastActive = a.clock()
	a.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			current := a.shares[shareId]
			if current == nil {
				return
			}
			if current.inFlight > 0 {
				current.inFlight--
			}
			current.lastActive = a.clock()
		})
	}
}

// Expired returns share IDs with no in-flight deliveries that have been idle for at least timeout.
func (a *Activity) Expired(timeout time.Duration) []string {
	if timeout <= 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock()
	var expired []string
	for id, entry := range a.shares {
		if isIdle(entry, now, timeout) {
			expired = append(expired, id)
		}
	}
	return expired
}

// Forget removes tracked entries for the given share IDs.
func (a *Activity) Forget(ids ...string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, id := range ids {
		delete(a.shares, id)
	}
}

// ForgetIdle removes tracked entries only if they are still idle at or past timeout.
func (a *Activity) ForgetIdle(ids []string, timeout time.Duration) {
	if timeout <= 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock()
	for _, id := range ids {
		if isIdle(a.shares[id], now, timeout) {
			delete(a.shares, id)
		}
	}
}
