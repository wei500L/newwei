package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/wei500L/newwei/apps/api-go/internal/authhttp"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/queue"
)

// heartbeatInterval is the SSE keep-alive cadence required by the contract.
const heartbeatInterval = 20 * time.Second

// EventSource is the realtime fan-out the SSE handler subscribes to. The
// production implementation wraps queue.SubscribeRunEvents over the shared Redis
// client; tests inject a fake channel.
type EventSource interface {
	SubscribeRunEvents(ctx context.Context, orgID, runID string) (<-chan domain.RunRealtimeEvent, func(), error)
}

// redisEventSource adapts queue.SubscribeRunEvents to EventSource.
type redisEventSource struct{ client *redis.Client }

// NewRedisEventSource builds the production EventSource over the shared Redis client.
func NewRedisEventSource(client *redis.Client) EventSource { return redisEventSource{client: client} }

// SubscribeRunEvents implements EventSource.
func (s redisEventSource) SubscribeRunEvents(ctx context.Context, orgID, runID string) (<-chan domain.RunRealtimeEvent, func(), error) {
	return queue.SubscribeRunEvents(ctx, s.client, orgID, runID)
}

// streamRun serves GET /runs/:id/stream. It authenticates, verifies the run
// belongs to the caller's org (GetRun is org-scoped, so a foreign run is a 404),
// subscribes to the run's realtime channel and streams step/state/done events
// with a 20s heartbeat. The stream closes on client disconnect or a terminal run.
func (h *Handler) streamRun(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	if h.store == nil || h.events == nil {
		authhttp.WriteInternalFailure(w, r)
		return
	}
	run, err := h.store.GetRun(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}

	events, cancel, err := h.events.SubscribeRunEvents(r.Context(), identity.OrgID, id)
	if err != nil {
		authhttp.WriteRedisFailure(w, r)
		return
	}
	defer cancel()

	flusher, ok := w.(http.Flusher)
	if !ok {
		authhttp.WriteInternalFailure(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// A run that already reached a terminal state has no future events; emit a
	// single done event so the console closes the EventSource deterministically.
	if run.Status.IsTerminal() {
		_ = writeSSEEvent(w, flusher, "done", domain.RunDoneSnapshot{
			RunID:      run.ID,
			Status:     run.Status,
			StopReason: run.StopReason,
			FinishedAt: run.FinishedAt,
		})
		return
	}

	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case event, ok := <-events:
			if !ok {
				return
			}
			if err := h.writeRunEvent(w, flusher, event); err != nil {
				return
			}
			if event.Kind == domain.RunEventKindDone {
				return
			}
		}
	}
}

// writeRunEvent renders one realtime event as an SSE frame.
func (h *Handler) writeRunEvent(w http.ResponseWriter, flusher http.Flusher, event domain.RunRealtimeEvent) error {
	switch event.Kind {
	case domain.RunEventKindStep:
		if event.Step == nil {
			return nil
		}
		return writeSSEEvent(w, flusher, "step", toStepDTO(event.Step))
	case domain.RunEventKindState:
		if event.State == nil {
			return nil
		}
		return writeSSEEvent(w, flusher, "state", event.State)
	case domain.RunEventKindDone:
		if event.Done == nil {
			return nil
		}
		return writeSSEEvent(w, flusher, "done", event.Done)
	default:
		return nil
	}
}

// writeSSEEvent marshals payload and writes one "event:"/"data:" frame.
func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, name string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
