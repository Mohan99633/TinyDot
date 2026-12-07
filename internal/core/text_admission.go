package core

import (
	"container/list"
	"context"
	"errors"
	"sync"
	"time"
)

const (
	maxQueuedTextRequests = 4
	textQueueTimeout      = 20 * time.Second
)

var (
	ErrTextQueueFull    = errors.New("the CPU text queue is full; retry later")
	ErrTextQueueTimeout = errors.New("the CPU text queue wait expired; retry later")
)

// textAdmission gives one request at a time access to the CPU text worker.
// A queued request owns the slot when its channel closes.
type textAdmission struct {
	mu      sync.Mutex
	active  bool
	waiting list.List // chan struct{}
}

func (a *textAdmission) acquireIdle() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active {
		return false
	}
	a.active = true
	return true
}

func (a *textAdmission) acquire(ctx context.Context) error {
	a.mu.Lock()
	if err := ctx.Err(); err != nil {
		a.mu.Unlock()
		return err
	}
	if !a.active {
		a.active = true
		a.mu.Unlock()
		return nil
	}
	if a.waiting.Len() == maxQueuedTextRequests {
		a.mu.Unlock()
		return ErrTextQueueFull
	}
	wait, cancel := context.WithTimeout(ctx, textQueueTimeout)
	defer cancel()
	ready := make(chan struct{})
	entry := a.waiting.PushBack(ready)
	a.mu.Unlock()

	select {
	case <-ready:
	case <-wait.Done():
	}
	if wait.Err() != nil {
		a.mu.Lock()
		select {
		case <-ready:
			// A grant raced with cancellation. Pass it to the next waiter.
			a.advance()
		default:
			a.waiting.Remove(entry)
		}
		a.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrTextQueueTimeout
	}
	return nil
}

func (a *textAdmission) release() {
	a.mu.Lock()
	a.advance()
	a.mu.Unlock()
}

// advance runs with mu held.
func (a *textAdmission) advance() {
	next := a.waiting.Front()
	if next == nil {
		a.active = false
		return
	}
	close(a.waiting.Remove(next).(chan struct{}))
}
