package memory

import (
	"sync"
	"time"
)

// ContextWindow manages automatic context window sizing and summarization.
type ContextWindow struct {
	mu          sync.Mutex
	messages    []WindowMessage
	maxMessages int
	maxTokens   int
}

// WindowMessage is a message in the context window.
type WindowMessage struct {
	Role    string    `json:"role"`
	Content string    `json:"content"`
	Tokens  int       `json:"tokens"`
	AddedAt time.Time `json:"added_at"`
}

// NewContextWindow creates a new sliding context window.
func NewContextWindow(maxMessages, maxTokens int) *ContextWindow {
	if maxMessages <= 0 {
		maxMessages = 100
	}
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	return &ContextWindow{
		maxMessages: maxMessages,
		maxTokens:   maxTokens,
	}
}

// Add adds a message to the context window, evicting old ones if needed.
func (cw *ContextWindow) Add(role, content string) {
	cw.mu.Lock()
	defer cw.mu.Unlock()

	tokens := len(content) / 4 // rough estimate
	msg := WindowMessage{
		Role:    role,
		Content: content,
		Tokens:  tokens,
		AddedAt: time.Now().UTC(),
	}

	cw.messages = append(cw.messages, msg)

	// Evict oldest messages if over limits
	for len(cw.messages) > cw.maxMessages {
		cw.messages = cw.messages[1:]
	}

	totalTokens := 0
	for _, m := range cw.messages {
		totalTokens += m.Tokens
	}
	for totalTokens > cw.maxTokens && len(cw.messages) > 1 {
		totalTokens -= cw.messages[0].Tokens
		cw.messages = cw.messages[1:]
	}
}

// Messages returns all current messages.
func (cw *ContextWindow) Messages() []WindowMessage {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	result := make([]WindowMessage, len(cw.messages))
	copy(result, cw.messages)
	return result
}

// TokenCount returns the total token count.
func (cw *ContextWindow) TokenCount() int {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	total := 0
	for _, m := range cw.messages {
		total += m.Tokens
	}
	return total
}
