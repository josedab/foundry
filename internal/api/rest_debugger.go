package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/foundry-ai/foundry/internal/replay"
)

// --- Debugger: Breakpoints ---

// debuggerSetBreakpoint sets a breakpoint on a step within an execution.
func (s *RESTServer) debuggerSetBreakpoint(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var bp replay.Breakpoint
	if err := json.NewDecoder(r.Body).Decode(&bp); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.visualDebugger.Debugger().SetBreakpoint(executionID, &bp); err != nil {
		s.writeInternalError(w, r, "failed to set breakpoint", err)
		return
	}
	writeJSON(w, http.StatusCreated, bp)
}

// debuggerRemoveBreakpoint removes a breakpoint from a step.
func (s *RESTServer) debuggerRemoveBreakpoint(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	stepID := chi.URLParam(r, "stepId")
	if executionID == "" || stepID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId and stepId are required")
		return
	}
	s.visualDebugger.Debugger().RemoveBreakpoint(executionID, stepID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

// debuggerListBreakpoints returns all breakpoints set for an execution.
func (s *RESTServer) debuggerListBreakpoints(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	bps := s.visualDebugger.Debugger().ListBreakpoints(executionID)
	if bps == nil {
		bps = []*replay.Breakpoint{}
	}
	writeJSON(w, http.StatusOK, bps)
}

// --- Debugger: DAG & Timeline ---

// debuggerGetDAG returns the DAG visualization for the debugger.
func (s *RESTServer) debuggerGetDAG(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	layout, err := s.visualDebugger.BuildDAGLayout(r.Context(), executionID)
	if err != nil {
		s.logError(r, "failed to build DAG layout")
		s.writeInternalError(w, r, "failed to build DAG", err)
		return
	}
	writeJSON(w, http.StatusOK, layout)
}

// debuggerGetTimeline returns the debugger timeline view for an execution.
func (s *RESTServer) debuggerGetTimeline(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	timeline, err := s.visualDebugger.GetExecutionTimeline(r.Context(), executionID)
	if err != nil {
		s.logError(r, "failed to get execution timeline")
		s.writeInternalError(w, r, "failed to get timeline", err)
		return
	}
	writeJSON(w, http.StatusOK, timeline)
}

// --- Debugger: Step Inspection ---

// debuggerInspectStep returns detailed step state for debugger inspection.
func (s *RESTServer) debuggerInspectStep(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	stepID := chi.URLParam(r, "stepId")
	if executionID == "" || stepID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId and stepId are required")
		return
	}
	detail, err := s.visualDebugger.InspectStep(r.Context(), executionID, stepID)
	if err != nil {
		s.writeInternalError(w, r, "failed to inspect step", err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// --- Debugger: Time-Travel ---

// debuggerGetScrubber returns scrubber data for time-travel debugging.
func (s *RESTServer) debuggerGetScrubber(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	scrubber := s.visualDebugger.Debugger().BuildScrubber(executionID)
	writeJSON(w, http.StatusOK, scrubber)
}

// debuggerGetStates returns execution state snapshots at each step.
func (s *RESTServer) debuggerGetStates(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	states := s.visualDebugger.Debugger().GetStates(executionID)
	if states == nil {
		states = []replay.DebugState{}
	}
	writeJSON(w, http.StatusOK, states)
}

// debuggerGetDiff returns state diffs between execution steps.
func (s *RESTServer) debuggerGetDiff(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	fromStr := r.URL.Query().Get("from")
	toStr := r.URL.Query().Get("to")
	if fromStr == "" || toStr == "" {
		writeError(w, r, http.StatusBadRequest, "from and to query parameters are required")
		return
	}
	fromIdx, err := strconv.Atoi(fromStr)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid from index")
		return
	}
	toIdx, err := strconv.Atoi(toStr)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid to index")
		return
	}
	diff, err := s.visualDebugger.Debugger().ComputeDiff(executionID, fromIdx, toIdx)
	if err != nil {
		s.writeInternalError(w, r, "failed to compute diff", err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

// --- Debugger: Checkpoints ---

// debuggerCreateCheckpoint creates a debugger checkpoint for later replay.
func (s *RESTServer) debuggerCreateCheckpoint(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		StepID string `json:"step_id"`
		Label  string `json:"label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	cp, err := s.visualDebugger.CreateCheckpoint(r.Context(), executionID, req.StepID, req.Label)
	if err != nil {
		s.writeInternalError(w, r, "failed to create checkpoint", err)
		return
	}
	writeJSON(w, http.StatusCreated, cp)
}

// debuggerListCheckpoints returns all debugger checkpoints for an execution.
func (s *RESTServer) debuggerListCheckpoints(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	cps := s.visualDebugger.CheckpointMgr().ListCheckpoints(executionID)
	if cps == nil {
		cps = []*replay.Checkpoint{}
	}
	writeJSON(w, http.StatusOK, cps)
}

// debuggerReplayCheckpoint replays execution from a debugger checkpoint.
func (s *RESTServer) debuggerReplayCheckpoint(w http.ResponseWriter, r *http.Request) {
	checkpointID := chi.URLParam(r, "checkpointId")
	if checkpointID == "" {
		writeError(w, r, http.StatusBadRequest, "checkpointId is required")
		return
	}
	result, err := s.visualDebugger.ReplayFromCheckpoint(r.Context(), checkpointID)
	if err != nil {
		s.writeInternalError(w, r, "failed to replay from checkpoint", err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

// --- Debugger: Collaborative Sessions ---

// debuggerCreateSession creates a collaborative debugger session.
func (s *RESTServer) debuggerCreateSession(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		ExecutionID string `json:"execution_id"`
		UserID      string `json:"user_id"`
		TTLMinutes  int    `json:"ttl_minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ExecutionID == "" || req.UserID == "" {
		writeError(w, r, http.StatusBadRequest, "execution_id and user_id are required")
		return
	}
	ttl := 24 * time.Hour
	if req.TTLMinutes > 0 {
		ttl = time.Duration(req.TTLMinutes) * time.Minute
	}
	session, err := s.visualDebugger.Debugger().CreateCollaborativeSession(req.ExecutionID, req.UserID, ttl)
	if err != nil {
		s.writeInternalError(w, r, "failed to create session", err)
		return
	}
	writeJSON(w, http.StatusCreated, session)
}

// debuggerJoinSession joins an existing debugger session.
func (s *RESTServer) debuggerJoinSession(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionId")
	if sessionID == "" {
		writeError(w, r, http.StatusBadRequest, "sessionId is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		ShareToken string `json:"share_token"`
		UserID     string `json:"user_id"`
		Name       string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ShareToken == "" || req.UserID == "" {
		writeError(w, r, http.StatusBadRequest, "share_token and user_id are required")
		return
	}
	if req.Name == "" {
		req.Name = req.UserID
	}
	session, err := s.visualDebugger.Debugger().JoinSession(req.ShareToken, req.UserID, req.Name)
	if err != nil {
		s.writeInternalError(w, r, "failed to join session", err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

// debuggerGetSession returns details of a debugger session.
func (s *RESTServer) debuggerGetSession(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionId")
	if sessionID == "" {
		writeError(w, r, http.StatusBadRequest, "sessionId is required")
		return
	}
	session, err := s.visualDebugger.Debugger().GetSession(sessionID)
	if err != nil {
		s.writeInternalError(w, r, "failed to get session", err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

// debuggerAnnotate adds an annotation to a debugger session.
func (s *RESTServer) debuggerAnnotate(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionId")
	if sessionID == "" {
		writeError(w, r, http.StatusBadRequest, "sessionId is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		UserID  string `json:"user_id"`
		StateID string `json:"state_id"`
		StepID  string `json:"step_id"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.UserID == "" || req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "user_id and content are required")
		return
	}
	annotation, err := s.visualDebugger.Debugger().AddAnnotation(sessionID, req.UserID, req.StateID, req.StepID, req.Content)
	if err != nil {
		s.writeInternalError(w, r, "failed to add annotation", err)
		return
	}
	writeJSON(w, http.StatusCreated, annotation)
}

// --- Debugger: Cost Breakdown ---

// debuggerGetCostBreakdown returns per-step cost breakdown from the debugger.
func (s *RESTServer) debuggerGetCostBreakdown(w http.ResponseWriter, r *http.Request) {
	executionID := chi.URLParam(r, "executionId")
	if executionID == "" {
		writeError(w, r, http.StatusBadRequest, "executionId is required")
		return
	}
	breakdown, err := s.visualDebugger.Engine().GetCostBreakdown(r.Context(), executionID)
	if err != nil {
		s.logError(r, "failed to get cost breakdown")
		s.writeInternalError(w, r, "failed to get cost breakdown", err)
		return
	}
	writeJSON(w, http.StatusOK, breakdown)
}
