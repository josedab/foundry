package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// streamEvents streams real-time execution events via Server-Sent Events.
func (s *RESTServer) streamEvents(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, r, http.StatusInternalServerError, "streaming not supported")
		return
	}

	// Limit SSE connections to 30 minutes to prevent resource exhaustion
	sseCtx, sseCancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer sseCancel()

	ch := s.eventBus.Subscribe(id)
	if ch == nil {
		writeError(w, r, http.StatusTooManyRequests, "too many subscribers for this execution")
		return
	}
	defer s.eventBus.Unsubscribe(id, ch)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	for {
		select {
		case <-sseCtx.Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(event)
			if err != nil {
				continue
			}
			eventType := strings.NewReplacer("\n", "", "\r", "").Replace(string(event.Type))
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, string(data))
			flusher.Flush()
		}
	}
}
