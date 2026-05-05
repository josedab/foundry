package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/foundry-ai/foundry/internal/events"
)

// createTrigger registers a new event trigger.
func (s *RESTServer) createTrigger(w http.ResponseWriter, r *http.Request) {
	if s.triggerManager == nil {
		writeError(w, r, http.StatusServiceUnavailable, "trigger manager not initialized")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Source              string `json:"source"`
		WorkflowID          string `json:"workflow_id"`
		Filter              string `json:"filter,omitempty"`
		DeduplicationWindow string `json:"deduplication_window,omitempty"`
		BatchConfig         *struct {
			MaxSize int    `json:"max_size"`
			MaxWait string `json:"max_wait"`
			Enabled bool   `json:"enabled"`
		} `json:"batch_config,omitempty"`
		DeadLetter *struct {
			MaxRetries int    `json:"max_retries"`
			RetryDelay string `json:"retry_delay"`
			DLQTopic   string `json:"dlq_topic"`
		} `json:"dead_letter,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	config := events.TriggerConfig{
		Source:     events.TriggerType(req.Source),
		WorkflowID: req.WorkflowID,
		Filter:     req.Filter,
	}

	if req.DeduplicationWindow != "" {
		d, err := time.ParseDuration(req.DeduplicationWindow)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid deduplication_window duration")
			return
		}
		config.DeduplicationWindow = d
	}

	if req.BatchConfig != nil {
		bc := &events.BatchConfig{
			MaxSize: req.BatchConfig.MaxSize,
			Enabled: req.BatchConfig.Enabled,
		}
		if req.BatchConfig.MaxWait != "" {
			d, err := time.ParseDuration(req.BatchConfig.MaxWait)
			if err != nil {
				writeError(w, r, http.StatusBadRequest, "invalid batch_config.max_wait duration")
				return
			}
			bc.MaxWait = d
		}
		config.BatchConfig = bc
	}

	if req.DeadLetter != nil {
		dl := &events.DeadLetterConfig{
			MaxRetries: req.DeadLetter.MaxRetries,
			DLQTopic:   req.DeadLetter.DLQTopic,
		}
		if req.DeadLetter.RetryDelay != "" {
			d, err := time.ParseDuration(req.DeadLetter.RetryDelay)
			if err != nil {
				writeError(w, r, http.StatusBadRequest, "invalid dead_letter.retry_delay duration")
				return
			}
			dl.RetryDelay = d
		}
		config.DeadLetter = dl
	}

	trigger, err := s.triggerManager.RegisterTrigger(config)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to register trigger")
		return
	}

	writeJSON(w, http.StatusCreated, trigger)
}

// listTriggers returns all registered triggers.
func (s *RESTServer) listTriggers(w http.ResponseWriter, r *http.Request) {
	if s.triggerManager == nil {
		writeError(w, r, http.StatusServiceUnavailable, "trigger manager not initialized")
		return
	}
	writeJSON(w, http.StatusOK, s.triggerManager.ListTriggers())
}

// removeTrigger removes a trigger by ID.
func (s *RESTServer) removeTrigger(w http.ResponseWriter, r *http.Request) {
	if s.triggerManager == nil {
		writeError(w, r, http.StatusServiceUnavailable, "trigger manager not initialized")
		return
	}

	id := chi.URLParam(r, "id")
	if err := s.triggerManager.RemoveTrigger(id); err != nil {
		writeError(w, r, http.StatusNotFound, "trigger not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// getTriggerEvents returns the event history for a trigger.
func (s *RESTServer) getTriggerEvents(w http.ResponseWriter, r *http.Request) {
	if s.triggerManager == nil {
		writeError(w, r, http.StatusServiceUnavailable, "trigger manager not initialized")
		return
	}

	id := chi.URLParam(r, "id")
	if _, err := s.triggerManager.GetTrigger(id); err != nil {
		writeError(w, r, http.StatusNotFound, "trigger not found")
		return
	}
	writeJSON(w, http.StatusOK, s.triggerManager.GetEventsByTrigger(id))
}

// testTrigger sends a test event to a specific trigger.
func (s *RESTServer) testTrigger(w http.ResponseWriter, r *http.Request) {
	if s.triggerManager == nil {
		writeError(w, r, http.StatusServiceUnavailable, "trigger manager not initialized")
		return
	}

	id := chi.URLParam(r, "id")
	trigger, err := s.triggerManager.GetTrigger(id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "trigger not found")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Payload json.RawMessage   `json:"payload"`
		Headers map[string]string `json:"headers,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	evt, err := s.triggerManager.ProcessEvent(string(trigger.Config.Source), req.Payload, req.Headers)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "event processing failed")
		return
	}
	writeJSON(w, http.StatusOK, evt)
}

// getDLQEntries returns all dead letter queue entries.
func (s *RESTServer) getDLQEntries(w http.ResponseWriter, r *http.Request) {
	if s.triggerManager == nil {
		writeError(w, r, http.StatusServiceUnavailable, "trigger manager not initialized")
		return
	}
	writeJSON(w, http.StatusOK, s.triggerManager.GetDLQEvents())
}

// retryDLQEntry retries a dead letter queue event.
func (s *RESTServer) retryDLQEntry(w http.ResponseWriter, r *http.Request) {
	if s.triggerManager == nil {
		writeError(w, r, http.StatusServiceUnavailable, "trigger manager not initialized")
		return
	}

	eventID := chi.URLParam(r, "eventId")
	evt, err := s.triggerManager.RetryDLQEvent(eventID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "event not found")
		return
	}
	writeJSON(w, http.StatusOK, evt)
}

// getTriggerStats returns aggregate trigger statistics.
func (s *RESTServer) getTriggerStats(w http.ResponseWriter, r *http.Request) {
	if s.triggerManager == nil {
		writeError(w, r, http.StatusServiceUnavailable, "trigger manager not initialized")
		return
	}
	writeJSON(w, http.StatusOK, s.triggerManager.GetStats())
}
