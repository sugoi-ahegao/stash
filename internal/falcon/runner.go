package falcon

// Falcon's own copy runner. Copies don't go through Stash's job manager, which
// runs one job at a time: there they'd wait behind scans and generates, and
// hold those up in turn. Here at most Settings.CopyParallel copies run at once
// (copy, verify, video check, move); the rest wait in a FIFO queue. Only the
// final scan is a Stash job. Progress, pause and resume are on the /falcon page.

import (
	"context"
	"time"
)

// run is a copy that is queued or running.
type run struct {
	started bool
	cancel  context.CancelFunc
	done    chan struct{} // closed when a started run ends
	phase   float64       // progress of the verifying or checking phase, 0 to 1
	speed   float64       // bytes a second while copying
}

// enqueue queues a copy and starts it if there's room. Call with s.mu held.
func (s *Service) enqueueLocked(hash string) *run {
	r := &run{done: make(chan struct{})}
	s.runs[hash] = r
	s.queue = append(s.queue, hash)
	s.inflight.Add(1)
	s.kickLocked()
	return r
}

// kickLocked starts queued copies, oldest first, while there's room. Call with
// s.mu held.
func (s *Service) kickLocked() {
	if s.holding {
		return
	}
	for len(s.queue) > 0 && s.activeLocked() < s.limit {
		hash := s.queue[0]
		s.queue = s.queue[1:]
		r := s.runs[hash]
		if r == nil {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		r.started = true
		r.cancel = cancel
		go func() {
			defer cancel()
			s.runCopy(ctx, hash, r)
			s.mu.Lock()
			if s.runs[hash] == r {
				delete(s.runs, hash)
			}
			close(r.done)
			s.inflight.Done()
			s.kickLocked()
			s.mu.Unlock()
		}()
	}
}

func (s *Service) activeLocked() int {
	n := 0
	for _, r := range s.runs {
		if r.started {
			n++
		}
	}
	return n
}

// setLimit changes how many copies run at once.
func (s *Service) setLimit(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limit = max(1, n)
	s.kickLocked()
}

// stopRun pauses a copy: a queued one leaves the queue (returns true: the
// caller records it paused), a running one is cancelled and waited for.
func (s *Service) stopRun(hash string, wait time.Duration) (dequeued bool) {
	s.mu.Lock()
	r := s.runs[hash]
	if r == nil {
		s.mu.Unlock()
		return false
	}
	if !r.started {
		delete(s.runs, hash)
		for i, h := range s.queue {
			if h == hash {
				s.queue = append(s.queue[:i], s.queue[i+1:]...)
				break
			}
		}
		s.inflight.Done()
		s.mu.Unlock()
		return true
	}
	r.cancel()
	s.mu.Unlock()
	select {
	case <-r.done:
	case <-time.After(wait):
	}
	return false
}

// cancelRun cancels a running copy without waiting (tests).
func (s *Service) cancelRun(hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.runs[hash]; r != nil && r.cancel != nil {
		r.cancel()
	}
}

// hold stops queued copies from starting; release lets them go (tests).
func (s *Service) hold() {
	s.mu.Lock()
	s.holding = true
	s.mu.Unlock()
}

func (s *Service) release() {
	s.mu.Lock()
	s.holding = false
	s.kickLocked()
	s.mu.Unlock()
}

// waitIdle waits until nothing is queued or running.
func (s *Service) waitIdle() { s.inflight.Wait() }

// fillRun adds a queued or running copy's live state to c. Call with s.mu held.
func (s *Service) fillRunLocked(c *Copy) {
	r := s.runs[c.Hash]
	if r == nil {
		return
	}
	c.Active = r.started
	c.PhaseProgress = r.phase
	c.Speed = r.speed
	if !r.started {
		for i, h := range s.queue {
			if h == c.Hash {
				c.Position = i + 1
				break
			}
		}
	}
}
