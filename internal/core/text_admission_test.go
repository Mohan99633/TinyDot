package core

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func queuedText(ctx context.Context, a *textAdmission) <-chan error {
	result := make(chan error, 1)
	go func() { result <- a.acquire(ctx) }()
	synctest.Wait()
	return result
}

func TestTextAdmissionFIFOAndCapacity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a textAdmission
		if err := a.acquire(t.Context()); err != nil {
			t.Fatal(err)
		}
		var pending [maxQueuedTextRequests]<-chan error
		for i := range pending {
			pending[i] = queuedText(t.Context(), &a)
		}
		if err := a.acquire(t.Context()); !errors.Is(err, ErrTextQueueFull) {
			t.Fatalf("overflow: %v", err)
		}
		for i, result := range pending {
			a.release()
			synctest.Wait()
			select {
			case err := <-result:
				if err != nil {
					t.Fatalf("waiter %d: %v", i, err)
				}
			default:
				t.Fatalf("waiter %d did not receive its turn", i)
			}
			for _, later := range pending[i+1:] {
				select {
				case err := <-later:
					t.Fatalf("waiter ran out of order: %v", err)
				default:
				}
			}
		}
		a.release()
		if err := a.acquire(t.Context()); err != nil {
			t.Fatalf("slot not reusable: %v", err)
		}
		a.release()
	})
}

func TestTextAdmissionCancellationPassesSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a textAdmission
		if err := a.acquire(t.Context()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		canceled := queuedText(ctx, &a)
		remaining := queuedText(t.Context(), &a)
		cancel()
		a.release()
		if err := <-canceled; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled waiter: %v", err)
		}
		if err := <-remaining; err != nil {
			t.Fatalf("next waiter did not inherit slot: %v", err)
		}
		a.release()
	})
}

func TestTextAdmissionTimeoutFreesCapacity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a textAdmission
		if err := a.acquire(t.Context()); err != nil {
			t.Fatal(err)
		}
		timed := queuedText(t.Context(), &a)
		time.Sleep(textQueueTimeout)
		if err := <-timed; !errors.Is(err, ErrTextQueueTimeout) {
			t.Fatalf("queue timeout: %v", err)
		}
		if a.waiting.Len() != 0 {
			t.Fatal("expired request still in queue")
		}
		remaining := queuedText(t.Context(), &a)
		a.release()
		if err := <-remaining; err != nil {
			t.Fatalf("request after timeout: %v", err)
		}
		a.release()
	})
}
