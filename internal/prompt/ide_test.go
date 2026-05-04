package prompt

import (
	"strings"
	"testing"
)

func TestIDECreateWorkspace(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, err := ide.CreateWorkspace("user-1", "my workspace")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ws.OwnerID != "user-1" || ws.Name != "my workspace" {
		t.Fatalf("unexpected workspace: owner=%s name=%s", ws.OwnerID, ws.Name)
	}
	if ws.ID == "" {
		t.Fatal("expected non-empty workspace ID")
	}
}

func TestIDECreateWorkspace_Validation(t *testing.T) {
	ide := NewIDE(NewRegistry())
	if _, err := ide.CreateWorkspace("", "name"); err == nil {
		t.Error("expected error for empty owner ID")
	}
	if _, err := ide.CreateWorkspace("user", ""); err == nil {
		t.Error("expected error for empty name")
	}
}

func TestIDEGetWorkspace(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user-1", "ws")
	got, err := ide.GetWorkspace(ws.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != ws.ID {
		t.Fatalf("expected workspace %s, got %s", ws.ID, got.ID)
	}
}

func TestIDEGetWorkspace_NotFound(t *testing.T) {
	ide := NewIDE(NewRegistry())
	_, err := ide.GetWorkspace("nonexistent")
	if err == nil {
		t.Error("expected error for missing workspace")
	}
}

func TestIDEListWorkspaces(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ide.CreateWorkspace("alice", "ws1")
	ide.CreateWorkspace("alice", "ws2")
	ide.CreateWorkspace("bob", "ws3")

	aliceWS := ide.ListWorkspaces("alice")
	if len(aliceWS) != 2 {
		t.Fatalf("expected 2 workspaces for alice, got %d", len(aliceWS))
	}

	bobWS := ide.ListWorkspaces("bob")
	if len(bobWS) != 1 {
		t.Fatalf("expected 1 workspace for bob, got %d", len(bobWS))
	}

	empty := ide.ListWorkspaces("nobody")
	if len(empty) != 0 {
		t.Fatalf("expected 0 workspaces, got %d", len(empty))
	}
}

func TestIDEDeleteWorkspace(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user", "ws")

	if err := ide.DeleteWorkspace(ws.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, err := ide.GetWorkspace(ws.ID)
	if err == nil {
		t.Error("expected error after deleting workspace")
	}
}

func TestIDEDeleteWorkspace_NotFound(t *testing.T) {
	ide := NewIDE(NewRegistry())
	if err := ide.DeleteWorkspace("nonexistent"); err == nil {
		t.Error("expected error for missing workspace")
	}
}

func TestIDECreateSession(t *testing.T) {
	reg := NewRegistry()
	tmpl, _ := reg.RegisterTemplate("greet", "Hello {{name}}", nil)
	ide := NewIDE(reg)
	ws, _ := ide.CreateWorkspace("user", "ws")

	session, err := ide.CreateSession(ws.ID, tmpl.ID, "Hello {{name}}")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if session.TemplateID != tmpl.ID {
		t.Fatalf("expected template %s, got %s", tmpl.ID, session.TemplateID)
	}
	if session.Content != "Hello {{name}}" {
		t.Fatalf("unexpected content: %s", session.Content)
	}
	if session.History.Cursor != -1 {
		t.Fatalf("expected cursor -1, got %d", session.History.Cursor)
	}
}

func TestIDECreateSession_NoTemplate(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user", "ws")

	session, err := ide.CreateSession(ws.ID, "", "freeform prompt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if session.TemplateID != "" {
		t.Fatalf("expected empty template ID, got %s", session.TemplateID)
	}
}

func TestIDECreateSession_Validation(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user", "ws")

	if _, err := ide.CreateSession(ws.ID, "", ""); err == nil {
		t.Error("expected error for empty content")
	}
	if _, err := ide.CreateSession("nonexistent", "", "content"); err == nil {
		t.Error("expected error for missing workspace")
	}
	if _, err := ide.CreateSession(ws.ID, "bad-template", "content"); err == nil {
		t.Error("expected error for missing template")
	}
}

func TestIDEGetSession(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user", "ws")
	session, _ := ide.CreateSession(ws.ID, "", "content")

	got, err := ide.GetSession(ws.ID, session.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != session.ID {
		t.Fatalf("expected session %s, got %s", session.ID, got.ID)
	}
}

func TestIDEGetSession_NotFound(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user", "ws")

	_, err := ide.GetSession(ws.ID, "nonexistent")
	if err == nil {
		t.Error("expected error for missing session")
	}
	_, err = ide.GetSession("nonexistent", "x")
	if err == nil {
		t.Error("expected error for missing workspace")
	}
}

func TestIDEEditAndUndoRedo(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user", "ws")
	session, _ := ide.CreateSession(ws.ID, "", "v1")

	// Apply two edits
	e1, err := ide.ApplyEdit(ws.ID, session.ID, "v2")
	if err != nil {
		t.Fatalf("edit 1: %v", err)
	}
	if e1.Before != "v1" || e1.After != "v2" {
		t.Fatalf("edit 1 mismatch: before=%s after=%s", e1.Before, e1.After)
	}

	_, err = ide.ApplyEdit(ws.ID, session.ID, "v3")
	if err != nil {
		t.Fatalf("edit 2: %v", err)
	}

	got, _ := ide.GetSession(ws.ID, session.ID)
	if got.Content != "v3" {
		t.Fatalf("expected v3, got %s", got.Content)
	}

	// Undo back to v2
	undone, err := ide.Undo(ws.ID, session.ID)
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if undone.Before != "v2" || undone.After != "v3" {
		t.Fatalf("undo entry mismatch: before=%s after=%s", undone.Before, undone.After)
	}
	got, _ = ide.GetSession(ws.ID, session.ID)
	if got.Content != "v2" {
		t.Fatalf("expected v2 after undo, got %s", got.Content)
	}

	// Undo back to v1
	_, err = ide.Undo(ws.ID, session.ID)
	if err != nil {
		t.Fatalf("undo 2: %v", err)
	}
	got, _ = ide.GetSession(ws.ID, session.ID)
	if got.Content != "v1" {
		t.Fatalf("expected v1 after double undo, got %s", got.Content)
	}

	// Nothing more to undo
	_, err = ide.Undo(ws.ID, session.ID)
	if err == nil {
		t.Error("expected error when nothing to undo")
	}

	// Redo back to v2
	redone, err := ide.Redo(ws.ID, session.ID)
	if err != nil {
		t.Fatalf("redo: %v", err)
	}
	if redone.After != "v2" {
		t.Fatalf("redo entry mismatch: after=%s", redone.After)
	}
	got, _ = ide.GetSession(ws.ID, session.ID)
	if got.Content != "v2" {
		t.Fatalf("expected v2 after redo, got %s", got.Content)
	}

	// Redo back to v3
	_, err = ide.Redo(ws.ID, session.ID)
	if err != nil {
		t.Fatalf("redo 2: %v", err)
	}
	got, _ = ide.GetSession(ws.ID, session.ID)
	if got.Content != "v3" {
		t.Fatalf("expected v3 after double redo, got %s", got.Content)
	}

	// Nothing more to redo
	_, err = ide.Redo(ws.ID, session.ID)
	if err == nil {
		t.Error("expected error when nothing to redo")
	}
}

func TestIDEEditTruncatesRedoHistory(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user", "ws")
	session, _ := ide.CreateSession(ws.ID, "", "v1")

	ide.ApplyEdit(ws.ID, session.ID, "v2")
	ide.ApplyEdit(ws.ID, session.ID, "v3")

	// Undo to v2
	ide.Undo(ws.ID, session.ID)

	// New edit from v2 should discard v3 from history
	ide.ApplyEdit(ws.ID, session.ID, "v4")

	got, _ := ide.GetSession(ws.ID, session.ID)
	if got.Content != "v4" {
		t.Fatalf("expected v4, got %s", got.Content)
	}

	// Redo should fail since v3 history was discarded
	_, err := ide.Redo(ws.ID, session.ID)
	if err == nil {
		t.Error("expected error: redo history should have been truncated")
	}

	// Undo should go to v2
	ide.Undo(ws.ID, session.ID)
	got, _ = ide.GetSession(ws.ID, session.ID)
	if got.Content != "v2" {
		t.Fatalf("expected v2 after undo, got %s", got.Content)
	}
}

func TestIDEApplyEdit_Validation(t *testing.T) {
	ide := NewIDE(NewRegistry())
	ws, _ := ide.CreateWorkspace("user", "ws")
	session, _ := ide.CreateSession(ws.ID, "", "content")

	if _, err := ide.ApplyEdit(ws.ID, session.ID, ""); err == nil {
		t.Error("expected error for empty content")
	}
	if _, err := ide.ApplyEdit("bad", session.ID, "x"); err == nil {
		t.Error("expected error for missing workspace")
	}
	if _, err := ide.ApplyEdit(ws.ID, "bad", "x"); err == nil {
		t.Error("expected error for missing session")
	}
}

func TestIDEPreviewPrompt(t *testing.T) {
	ide := NewIDE(NewRegistry())

	result, err := ide.PreviewPrompt(PreviewRequest{
		SessionID: "s1",
		Content:   "Hello {{name}}, welcome to {{place}}!",
		Model:     "gpt-4",
		Variables: map[string]string{
			"name":  "Alice",
			"place": "Wonderland",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Output != "Hello Alice, welcome to Wonderland!" {
		t.Fatalf("unexpected output: %s", result.Output)
	}
	if result.Model != "gpt-4" {
		t.Fatalf("expected model gpt-4, got %s", result.Model)
	}
	if result.TokensUsed != 5 {
		t.Fatalf("expected 5 tokens, got %d", result.TokensUsed)
	}
}

func TestIDEPreviewPrompt_Validation(t *testing.T) {
	ide := NewIDE(NewRegistry())

	if _, err := ide.PreviewPrompt(PreviewRequest{Content: "", Model: "gpt-4"}); err == nil {
		t.Error("expected error for empty content")
	}
	// Model is optional — preview performs variable substitution without calling a model
	result, err := ide.PreviewPrompt(PreviewRequest{Content: "hello world", Model: ""})
	if err != nil {
		t.Errorf("unexpected error for empty model: %v", err)
	}
	if result.Model != "" {
		t.Errorf("expected empty model, got %s", result.Model)
	}
}

func TestComputeDiff_EqualContent(t *testing.T) {
	diff := ComputeDiff("hello\nworld", "hello\nworld")
	if len(diff.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(diff.Lines))
	}
	for _, line := range diff.Lines {
		if line.Type != "equal" {
			t.Fatalf("expected equal, got %s", line.Type)
		}
	}
}

func TestComputeDiff_AddedLines(t *testing.T) {
	diff := ComputeDiff("hello", "hello\nworld")
	hasAdd := false
	for _, line := range diff.Lines {
		if line.Type == "add" && line.Content == "world" {
			hasAdd = true
		}
	}
	if !hasAdd {
		t.Fatal("expected an added line for 'world'")
	}
}

func TestComputeDiff_DeletedLines(t *testing.T) {
	diff := ComputeDiff("hello\nworld", "hello")
	hasDelete := false
	for _, line := range diff.Lines {
		if line.Type == "delete" && line.Content == "world" {
			hasDelete = true
		}
	}
	if !hasDelete {
		t.Fatal("expected a deleted line for 'world'")
	}
}

func TestComputeDiff_ModifiedLines(t *testing.T) {
	diff := ComputeDiff("line1\nold\nline3", "line1\nnew\nline3")
	hasDelete, hasAdd := false, false
	for _, line := range diff.Lines {
		if line.Type == "delete" && line.Content == "old" {
			hasDelete = true
		}
		if line.Type == "add" && line.Content == "new" {
			hasAdd = true
		}
	}
	if !hasDelete || !hasAdd {
		t.Fatal("expected delete of 'old' and add of 'new'")
	}
}

func TestCollaborationHub_Lifecycle(t *testing.T) {
	ide := NewIDE(NewRegistry())
	hub := ide.GetCollaborationHub()

	// Create session
	if err := hub.CreateSession("s1"); err != nil {
		t.Fatalf("create session: %v", err)
	}

	// Duplicate session
	if err := hub.CreateSession("s1"); err == nil {
		t.Error("expected error for duplicate session")
	}

	// Join
	alice, err := hub.JoinSession("s1", "Alice", "owner")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	bob, err := hub.JoinSession("s1", "Bob", "editor")
	if err != nil {
		t.Fatalf("join: %v", err)
	}

	collabs, err := hub.ListCollaborators("s1")
	if err != nil {
		t.Fatalf("list collaborators: %v", err)
	}
	if len(collabs) != 2 {
		t.Fatalf("expected 2 collaborators, got %d", len(collabs))
	}

	// Leave
	if err := hub.LeaveSession("s1", bob.ID); err != nil {
		t.Fatalf("leave: %v", err)
	}
	collabs, _ = hub.ListCollaborators("s1")
	if len(collabs) != 1 {
		t.Fatalf("expected 1 collaborator after leave, got %d", len(collabs))
	}

	// Comment
	comment, err := hub.AddComment("s1", alice.ID, "needs more detail", 42)
	if err != nil {
		t.Fatalf("add comment: %v", err)
	}
	if comment.Position != 42 {
		t.Fatalf("expected position 42, got %d", comment.Position)
	}

	comments, err := hub.ListComments("s1")
	if err != nil {
		t.Fatalf("list comments: %v", err)
	}
	if len(comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(comments))
	}

	// Resolve
	if err := hub.ResolveComment("s1", comment.ID); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	comments, _ = hub.ListComments("s1")
	if !comments[0].Resolved {
		t.Fatal("expected comment to be resolved")
	}
}

func TestCollaborationHub_Validation(t *testing.T) {
	hub := newCollaborationHub()

	if err := hub.CreateSession(""); err == nil {
		t.Error("expected error for empty session ID")
	}

	hub.CreateSession("s1")

	// Invalid role
	if _, err := hub.JoinSession("s1", "Alice", "admin"); err == nil {
		t.Error("expected error for invalid role")
	}

	// Empty name
	if _, err := hub.JoinSession("s1", "", "owner"); err == nil {
		t.Error("expected error for empty name")
	}

	// Session not found
	if _, err := hub.JoinSession("bad", "Alice", "owner"); err == nil {
		t.Error("expected error for missing session")
	}
	if err := hub.LeaveSession("bad", "x"); err == nil {
		t.Error("expected error for missing session")
	}
	if _, err := hub.AddComment("bad", "x", "c", 0); err == nil {
		t.Error("expected error for missing session")
	}
	if err := hub.ResolveComment("bad", "x"); err == nil {
		t.Error("expected error for missing session")
	}
	if _, err := hub.ListCollaborators("bad"); err == nil {
		t.Error("expected error for missing session")
	}
	if _, err := hub.ListComments("bad"); err == nil {
		t.Error("expected error for missing session")
	}

	// Leave nonexistent collaborator
	if err := hub.LeaveSession("s1", "nonexistent"); err == nil {
		t.Error("expected error for missing collaborator")
	}

	// Empty comment
	if _, err := hub.AddComment("s1", "a", "", 0); err == nil {
		t.Error("expected error for empty comment")
	}

	// Negative position
	if _, err := hub.AddComment("s1", "a", "c", -1); err == nil {
		t.Error("expected error for negative position")
	}

	// Resolve nonexistent comment
	if err := hub.ResolveComment("s1", "nonexistent"); err == nil {
		t.Error("expected error for missing comment")
	}
}

func TestPromptLinter_EmptyPrompt(t *testing.T) {
	linter := NewPromptLinter()
	result := linter.Lint("")
	if len(result.Warnings) != 1 || result.Warnings[0] != "prompt is empty" {
		t.Fatalf("expected empty prompt warning, got %v", result.Warnings)
	}
}

func TestPromptLinter_TooLong(t *testing.T) {
	linter := NewPromptLinter()
	linter.MaxLength = 50
	long := strings.Repeat("word ", 20)
	result := linter.Lint(long)

	found := false
	for _, w := range result.Warnings {
		if strings.Contains(w, "exceeds maximum length") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected max length warning")
	}
}

func TestPromptLinter_TooShort(t *testing.T) {
	linter := NewPromptLinter()
	result := linter.Lint("hi")
	found := false
	for _, w := range result.Warnings {
		if strings.Contains(w, "very short") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected short prompt warning")
	}
}

func TestPromptLinter_MissingExamples(t *testing.T) {
	linter := NewPromptLinter()
	result := linter.Lint("You should translate the text into French and return the result")
	found := false
	for _, s := range result.Suggestions {
		if strings.Contains(s, "examples") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected suggestion about examples")
	}
}

func TestPromptLinter_GoodPrompt(t *testing.T) {
	linter := NewPromptLinter()
	result := linter.Lint("You are a helpful assistant. You should translate text. For example, 'hello' becomes 'bonjour'.")
	if len(result.Warnings) != 0 {
		t.Fatalf("expected no warnings for good prompt, got %v", result.Warnings)
	}
}

func TestIDELintPrompt(t *testing.T) {
	ide := NewIDE(NewRegistry())
	result := ide.LintPrompt("")
	if len(result.Warnings) == 0 {
		t.Fatal("expected warnings for empty prompt")
	}
}

func TestIDEPreviewPrompt_NoVariables(t *testing.T) {
	ide := NewIDE(NewRegistry())
	result, err := ide.PreviewPrompt(PreviewRequest{
		Content: "plain prompt",
		Model:   "gpt-4",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Output != "plain prompt" {
		t.Fatalf("expected unchanged output, got %s", result.Output)
	}
}
