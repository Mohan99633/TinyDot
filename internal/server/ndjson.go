package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// serveEvents keeps streaming writes on the HTTP handler goroutine and waits
// for the producer to release resources after a disconnect or write failure.
func serveEvents(w http.ResponseWriter, r *http.Request, start, heartbeatEvent any, produce func(context.Context, func(any))) {
	encoder := json.NewEncoder(w)
	serveEventStream(w, r, "application/x-ndjson", start, heartbeatEvent, encoder.Encode, produce)
}

func serveEventStream(w http.ResponseWriter, r *http.Request, mediaType string, start, heartbeatEvent any, encode func(any) error, produce func(context.Context, func(any))) {
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("X-Accel-Buffering", "no")
	response := http.NewResponseController(w)
	write := func(event any) error {
		if err := response.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if err := encode(event); err != nil {
			return err
		}
		return response.Flush()
	}
	if err := write(start); err != nil {
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	events := make(chan any)
	go func() {
		defer close(events)
		produce(ctx, func(event any) {
			select {
			case events <- event:
			case <-ctx.Done():
			}
		})
	}()
	defer func() {
		cancel()
		for range events {
		}
	}()
	heartbeat := time.NewTicker(8 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if err := write(heartbeatEvent); err != nil {
				return
			}
		case event, ok := <-events:
			if !ok {
				return
			}
			if err := write(event); err != nil {
				return
			}
		}
	}
}
