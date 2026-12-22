package binding

import "sync"

type Repository struct {
	mu       sync.RWMutex
	bindings map[string]string
	sent     map[string]struct{}
}

func New() *Repository {
	return &Repository{bindings: make(map[string]string), sent: make(map[string]struct{})}
}

func (r *Repository) Bind(userID, chatID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bindings[userID] = chatID
}

func (r *Repository) Chat(userID string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	chatID, exists := r.bindings[userID]
	return chatID, exists
}

func (r *Repository) Sent(eventID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, exists := r.sent[eventID]
	return exists
}

func (r *Repository) MarkSent(eventID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent[eventID] = struct{}{}
}
