package storeadmin

import (
	"context"
	"sync"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

const (
	pushSubBuffer = 16
)

type pushJob struct {
	mu        sync.Mutex
	running   bool
	hasEvent  bool
	stage     wire.StoreAddStage
	progress  int
	sent      int64
	total     int64
	fileIndex int
	fileCount int
	done      chan struct{}
	overview  *wire.StoreOverview
	err       error
	subs      map[chan wire.StoreAddEvent]struct{}
}

func newPushJob() *pushJob {
	return &pushJob{
		running: true,
		stage:   wire.StoreAddSyncing,
		done:    make(chan struct{}),
		subs:    make(map[chan wire.StoreAddEvent]struct{}),
	}
}

func (j *pushJob) isRunning() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.running
}

func (j *pushJob) status() *wire.StorePushStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.running {
		return nil
	}
	return &wire.StorePushStatus{
		Stage:     j.stage,
		Progress:  j.progress,
		Sent:      j.sent,
		Total:     j.total,
		FileIndex: j.fileIndex,
		FileCount: j.fileCount,
	}
}

func (j *pushJob) publish(ev wire.StoreAddEvent) {
	if ev.Stage == wire.StoreAddUploading {
		ev.Progress = min(99, max(0, ev.Progress))
	} else {
		ev.Progress = 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.running {
		return
	}
	j.hasEvent = true
	j.stage = ev.Stage
	j.progress = ev.Progress
	j.sent = ev.Sent
	j.total = ev.Total
	j.fileIndex = ev.FileIndex
	j.fileCount = ev.FileCount
	for ch := range j.subs {
		select {
		case ch <- ev:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

func (j *pushJob) finish(ov wire.StoreOverview, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.running {
		return
	}
	j.running = false
	ov.Push = nil
	j.err = err
	if err == nil {
		ovCopy := ov
		j.overview = &ovCopy
	}
	close(j.done)
}

func (j *pushJob) result() (wire.StoreOverview, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.err != nil {
		return wire.StoreOverview{}, j.err
	}
	if j.overview != nil {
		return *j.overview, nil
	}
	return wire.StoreOverview{}, nil
}

func (j *pushJob) subscribe() (chan wire.StoreAddEvent, func(), bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.running {
		return nil, nil, true
	}
	ch := make(chan wire.StoreAddEvent, pushSubBuffer)
	if j.hasEvent {
		ch <- wire.StoreAddEvent{
			Stage:     j.stage,
			Progress:  j.progress,
			Sent:      j.sent,
			Total:     j.total,
			FileIndex: j.fileIndex,
			FileCount: j.fileCount,
		}
	}
	j.subs[ch] = struct{}{}
	unsub := func() {
		j.mu.Lock()
		delete(j.subs, ch)
		j.mu.Unlock()
	}
	return ch, unsub, false
}

func waitPushJob(ctx context.Context, job *pushJob, ch chan wire.StoreAddEvent, unsub func(), alreadyDone bool, progress func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
	if alreadyDone {
		return job.result()
	}
	defer unsub()
	for {
		select {
		case <-ctx.Done():
			return wire.StoreOverview{}, ctx.Err()
		case ev := <-ch:
			if progress != nil {
				progress(ev)
			}
		case <-job.done:
			for {
				select {
				case ev := <-ch:
					if progress != nil {
						progress(ev)
					}
				default:
					return job.result()
				}
			}
		}
	}
}

// StartPush runs a detached background draft push for owner/repo and streams progress to the caller until completion or disconnect.
func (s *Service) StartPush(ctx context.Context, owner, repo string, progress func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreOverview{}, err
	}
	slug := owner + "/" + repo

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return wire.StoreOverview{}, fault.ServerUnavailable
	}
	if existing := s.pushes[slug]; existing != nil && existing.isRunning() {
		ch, unsub, alreadyDone := existing.subscribe()
		s.mu.Unlock()
		return waitPushJob(ctx, existing, ch, unsub, alreadyDone, progress)
	}
	job := newPushJob()
	ch, unsub, alreadyDone := job.subscribe()
	s.pushes[slug] = job
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		lk := s.repoLock(slug)
		lk.mut.Lock()
		defer lk.mut.Unlock()
		ov, err := s.runPushDraftLocked(s.ctx, lk, owner, repo, job.publish)
		if err != nil && s.ctx.Err() != nil {
			err = fault.ServerUnavailable
		}
		job.finish(ov, err)
	}()

	return waitPushJob(ctx, job, ch, unsub, alreadyDone, progress)
}

// WatchPush attaches to an active or recently finished background draft push for owner/repo, or returns the current overview when idle.
func (s *Service) WatchPush(ctx context.Context, owner, repo string, progress func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreOverview{}, err
	}
	slug := owner + "/" + repo

	s.mu.Lock()
	job := s.pushes[slug]
	var (
		ch          chan wire.StoreAddEvent
		unsub       func()
		alreadyDone bool
	)
	if job != nil {
		ch, unsub, alreadyDone = job.subscribe()
	}
	s.mu.Unlock()

	if job == nil {
		return s.Overview(ctx, owner, repo)
	}
	return waitPushJob(ctx, job, ch, unsub, alreadyDone, progress)
}

func (s *Service) pushStatus(slug string) *wire.StorePushStatus {
	s.mu.Lock()
	job := s.pushes[slug]
	s.mu.Unlock()
	if job == nil {
		return nil
	}
	return job.status()
}

func (s *Service) requireNotPushing(slug string) error {
	s.mu.Lock()
	job := s.pushes[slug]
	s.mu.Unlock()
	if job != nil && job.isRunning() {
		return fault.Busy
	}
	return nil
}

func (s *Service) clearFinishedPush(slug string) {
	s.mu.Lock()
	if job := s.pushes[slug]; job != nil && !job.isRunning() {
		delete(s.pushes, slug)
	}
	s.mu.Unlock()
}

func (s *Service) lockMutation(slug string) (*repoMutex, error) {
	if err := s.requireNotPushing(slug); err != nil {
		return nil, err
	}
	lk := s.repoLock(slug)
	lk.mut.Lock()
	if err := s.requireNotPushing(slug); err != nil {
		lk.mut.Unlock()
		return nil, err
	}
	s.clearFinishedPush(slug)
	return lk, nil
}
