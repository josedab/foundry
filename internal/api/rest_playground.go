package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/foundry-ai/foundry/internal/prompt"
)

// ── Workspace CRUD ───────────────────────────────────────────────────────────

// playgroundCreateWorkspace creates a new playground workspace.
func (s *RESTServer) playgroundCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		OwnerID string `json:"owner_id"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.OwnerID == "" || req.Name == "" {
		writeError(w, r, http.StatusBadRequest, "owner_id and name are required")
		return
	}

	ws, err := s.playgroundService.IDE().CreateWorkspace(req.OwnerID, req.Name)
	if err != nil {
		s.logError(r, "failed to create workspace", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "failed to create workspace", err)
		return
	}
	writeJSON(w, http.StatusCreated, ws)
}

// playgroundListWorkspaces returns all playground workspaces.
func (s *RESTServer) playgroundListWorkspaces(w http.ResponseWriter, r *http.Request) {
	ownerID := r.URL.Query().Get("owner_id")
	workspaces := s.playgroundService.IDE().ListWorkspaces(ownerID)
	if workspaces == nil {
		workspaces = []*prompt.Workspace{}
	}
	writeJSON(w, http.StatusOK, workspaces)
}

// playgroundGetWorkspace returns a playground workspace by ID.
func (s *RESTServer) playgroundGetWorkspace(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ws, err := s.playgroundService.IDE().GetWorkspace(id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "workspace not found")
		return
	}
	writeJSON(w, http.StatusOK, ws)
}

// playgroundDeleteWorkspace removes a playground workspace.
func (s *RESTServer) playgroundDeleteWorkspace(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.playgroundService.IDE().DeleteWorkspace(id); err != nil {
		writeError(w, r, http.StatusNotFound, "workspace not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// ── Session management ───────────────────────────────────────────────────────

// playgroundCreateSession creates a new editing session within a workspace.
func (s *RESTServer) playgroundCreateSession(w http.ResponseWriter, r *http.Request) {
	wsID := chi.URLParam(r, "id")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		TemplateID string `json:"template_id"`
		Content    string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "content is required")
		return
	}

	sess, err := s.playgroundService.IDE().CreateSession(wsID, req.TemplateID, req.Content)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to create session")
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

// playgroundGetSession returns a playground session by ID.
func (s *RESTServer) playgroundGetSession(w http.ResponseWriter, r *http.Request) {
	wsID := chi.URLParam(r, "wsId")
	sessID := chi.URLParam(r, "sessId")
	sess, err := s.playgroundService.IDE().GetSession(wsID, sessID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// playgroundApplyEdit applies an edit operation to a playground session.
func (s *RESTServer) playgroundApplyEdit(w http.ResponseWriter, r *http.Request) {
	wsID := chi.URLParam(r, "wsId")
	sessID := chi.URLParam(r, "sessId")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "content is required")
		return
	}

	entry, err := s.playgroundService.IDE().ApplyEdit(wsID, sessID, req.Content)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to apply edit")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// playgroundUndo undoes the last edit in a playground session.
func (s *RESTServer) playgroundUndo(w http.ResponseWriter, r *http.Request) {
	wsID := chi.URLParam(r, "wsId")
	sessID := chi.URLParam(r, "sessId")
	entry, err := s.playgroundService.IDE().Undo(wsID, sessID)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "undo failed")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// playgroundRedo redoes the last undone edit in a playground session.
func (s *RESTServer) playgroundRedo(w http.ResponseWriter, r *http.Request) {
	wsID := chi.URLParam(r, "wsId")
	sessID := chi.URLParam(r, "sessId")
	entry, err := s.playgroundService.IDE().Redo(wsID, sessID)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "redo failed")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// ── Preview / Live test / Compare ────────────────────────────────────────────

// playgroundPreview renders a preview of the current workflow state.
func (s *RESTServer) playgroundPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req prompt.PreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "content is required")
		return
	}

	result, err := s.playgroundService.IDE().PreviewPrompt(req)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "preview failed")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// playgroundLiveTest runs a live test of the workflow in the playground.
func (s *RESTServer) playgroundLiveTest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req prompt.LiveTestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" || req.Model == "" {
		writeError(w, r, http.StatusBadRequest, "content and model are required")
		return
	}

	result, err := s.playgroundService.LiveTest(req)
	if err != nil {
		s.logError(r, "live test failed", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "live test failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// playgroundCompare compares two workflow versions side by side.
func (s *RESTServer) playgroundCompare(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Content   string            `json:"content"`
		Variables map[string]string `json:"variables,omitempty"`
		Models    []string          `json:"models"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" || len(req.Models) == 0 {
		writeError(w, r, http.StatusBadRequest, "content and models are required")
		return
	}

	results, err := s.playgroundService.CompareModels(req.Content, req.Variables, req.Models)
	if err != nil {
		s.logError(r, "model comparison failed", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "model comparison failed", err)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

// playgroundLint lints the current workflow definition in the playground.
func (s *RESTServer) playgroundLint(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "content is required")
		return
	}

	result := s.playgroundService.IDE().LintPrompt(req.Content)
	writeJSON(w, http.StatusOK, result)
}

// ── Collaboration ────────────────────────────────────────────────────────────

// playgroundCollabCreate creates a collaboration session for shared editing.
func (s *RESTServer) playgroundCollabCreate(w http.ResponseWriter, r *http.Request) {
	sessID := chi.URLParam(r, "sessId")
	hub := s.playgroundService.IDE().GetCollaborationHub()
	if err := hub.CreateSession(sessID); err != nil {
		writeError(w, r, http.StatusConflict, "session already exists")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"session_id": sessID})
}

// playgroundCollabJoin joins an existing collaboration session.
func (s *RESTServer) playgroundCollabJoin(w http.ResponseWriter, r *http.Request) {
	sessID := chi.URLParam(r, "sessId")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" || req.Role == "" {
		writeError(w, r, http.StatusBadRequest, "name and role are required")
		return
	}

	hub := s.playgroundService.IDE().GetCollaborationHub()
	collab, err := hub.JoinSession(sessID, req.Name, req.Role)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to join session")
		return
	}
	writeJSON(w, http.StatusOK, collab)
}

// playgroundCollabMembers returns members of a collaboration session.
func (s *RESTServer) playgroundCollabMembers(w http.ResponseWriter, r *http.Request) {
	sessID := chi.URLParam(r, "sessId")
	hub := s.playgroundService.IDE().GetCollaborationHub()
	members, err := hub.ListCollaborators(sessID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, http.StatusOK, members)
}

// playgroundCollabAddComment adds a comment to a collaboration session.
func (s *RESTServer) playgroundCollabAddComment(w http.ResponseWriter, r *http.Request) {
	sessID := chi.URLParam(r, "sessId")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		AuthorID string `json:"author_id"`
		Content  string `json:"content"`
		Position int    `json:"position"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "content is required")
		return
	}

	hub := s.playgroundService.IDE().GetCollaborationHub()
	comment, err := hub.AddComment(sessID, req.AuthorID, req.Content, req.Position)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to add comment")
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

// playgroundCollabListComments returns comments in a collaboration session.
func (s *RESTServer) playgroundCollabListComments(w http.ResponseWriter, r *http.Request) {
	sessID := chi.URLParam(r, "sessId")
	hub := s.playgroundService.IDE().GetCollaborationHub()
	comments, err := hub.ListComments(sessID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, http.StatusOK, comments)
}

// playgroundCollabResolveComment resolves a comment in a collaboration session.
func (s *RESTServer) playgroundCollabResolveComment(w http.ResponseWriter, r *http.Request) {
	sessID := chi.URLParam(r, "sessId")
	commentID := chi.URLParam(r, "commentId")
	hub := s.playgroundService.IDE().GetCollaborationHub()
	if err := hub.ResolveComment(sessID, commentID); err != nil {
		writeError(w, r, http.StatusNotFound, "comment not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// ── Templates & Experiments ──────────────────────────────────────────────────

// playgroundRegisterTemplate registers a reusable playground template.
func (s *RESTServer) playgroundRegisterTemplate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Name     string            `json:"name"`
		Content  string            `json:"content"`
		Metadata map[string]string `json:"metadata,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" || req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "name and content are required")
		return
	}

	tmpl, err := s.playgroundService.IDE().GetRegistry().RegisterTemplate(req.Name, req.Content, req.Metadata)
	if err != nil {
		s.logError(r, "failed to register template", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "failed to register template", err)
		return
	}
	writeJSON(w, http.StatusCreated, tmpl)
}

// playgroundListTemplates returns all registered playground templates.
func (s *RESTServer) playgroundListTemplates(w http.ResponseWriter, r *http.Request) {
	names := s.playgroundService.IDE().GetRegistry().ListTemplates()
	writeJSON(w, http.StatusOK, names)
}

// playgroundCreateExperiment creates a new playground experiment for A/B comparison.
func (s *RESTServer) playgroundCreateExperiment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Name        string           `json:"name"`
		Description string           `json:"description"`
		Variants    []prompt.Variant `json:"variants"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" || len(req.Variants) == 0 {
		writeError(w, r, http.StatusBadRequest, "name and variants are required")
		return
	}

	exp, err := s.playgroundService.IDE().GetRegistry().CreateExperiment(req.Name, req.Description, req.Variants)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to create experiment")
		return
	}
	writeJSON(w, http.StatusCreated, exp)
}

// playgroundGetExperiment returns a playground experiment by ID.
func (s *RESTServer) playgroundGetExperiment(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	exp, err := s.playgroundService.IDE().GetRegistry().GetExperiment(id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, exp)
}
