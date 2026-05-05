package prompt

import (
	"testing"
)

func TestLiveTest_MockResponse(t *testing.T) {
	ps := NewPlaygroundService(NewIDE(NewRegistry()))

	result, err := ps.LiveTest(LiveTestRequest{
		Content: "Hello {{name}}, what is {{topic}}?",
		Model:   "gpt-4o",
		Variables: map[string]string{
			"name":  "Alice",
			"topic": "AI",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.RenderedPrompt != "Hello Alice, what is AI?" {
		t.Fatalf("got rendered %q, want %q", result.RenderedPrompt, "Hello Alice, what is AI?")
	}
	if result.Model != "gpt-4o" {
		t.Fatalf("got model %q, want gpt-4o", result.Model)
	}
	// Mock response should contain model name
	if result.ModelResponse == "" {
		t.Fatal("expected non-empty mock response")
	}
}

func TestLiveTest_WithCallback(t *testing.T) {
	ps := NewPlaygroundService(NewIDE(NewRegistry()))
	ps.SetLLMCallback(func(model, prompt string) (string, float64, error) {
		return "42 is the answer", 0.05, nil
	})

	result, err := ps.LiveTest(LiveTestRequest{
		Content: "What is the meaning of life?",
		Model:   "gpt-4o",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ModelResponse != "42 is the answer" {
		t.Fatalf("got %q, want %q", result.ModelResponse, "42 is the answer")
	}
	if result.CostUSD != 0.05 {
		t.Fatalf("got cost %f, want 0.05", result.CostUSD)
	}
}

func TestLiveTest_Validation(t *testing.T) {
	ps := NewPlaygroundService(NewIDE(NewRegistry()))

	_, err := ps.LiveTest(LiveTestRequest{})
	if err == nil {
		t.Fatal("expected error for empty content")
	}

	_, err = ps.LiveTest(LiveTestRequest{Content: "test"})
	if err == nil {
		t.Fatal("expected error for empty model")
	}
}

func TestCompareModels(t *testing.T) {
	ps := NewPlaygroundService(NewIDE(NewRegistry()))

	results, err := ps.CompareModels("Hello", nil, []string{"gpt-4o", "gpt-4o-mini"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Model != "gpt-4o" {
		t.Fatalf("expected gpt-4o first, got %s", results[0].Model)
	}
}

func TestCompareModels_Empty(t *testing.T) {
	ps := NewPlaygroundService(NewIDE(NewRegistry()))
	_, err := ps.CompareModels("Hello", nil, nil)
	if err == nil {
		t.Fatal("expected error for empty models")
	}
}

func TestPlaygroundSession(t *testing.T) {
	ps := NewPlaygroundService(NewIDE(NewRegistry()))

	sess := ps.CreatePlaygroundSession()
	if sess.ID == "" {
		t.Fatal("expected non-empty session ID")
	}

	got, err := ps.GetPlaygroundSession(sess.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != sess.ID {
		t.Fatalf("got ID %s, want %s", got.ID, sess.ID)
	}

	err = ps.RecordTestResult(sess.ID, LiveTestResult{Model: "gpt-4o"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, _ = ps.GetPlaygroundSession(sess.ID)
	if len(got.History) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(got.History))
	}

	_, err = ps.GetPlaygroundSession("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent session")
	}
}
