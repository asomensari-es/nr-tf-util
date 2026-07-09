package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

// mustJSON marshals v to JSON, panicking on error. For use in test helpers only.
func mustJSON(v interface{}) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// mockNG is a thread-safe NerdGrapher that returns pre-canned JSON responses in
// FIFO order. Safe for concurrent callers (e.g. legacyConditionsAuditFetcher).
type mockNG struct {
	mu        sync.Mutex
	responses []string
	call      int
}

func newMock(responses ...string) *mockNG {
	return &mockNG{responses: responses}
}

func (m *mockNG) QueryWithResponseAndContext(
	_ context.Context,
	_ string,
	_ map[string]interface{},
	response interface{},
) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.call >= len(m.responses) {
		return fmt.Errorf("unexpected call %d (only %d response(s) queued)", m.call+1, len(m.responses))
	}
	data := m.responses[m.call]
	m.call++
	return json.Unmarshal([]byte(data), response)
}

func (m *mockNG) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.call
}
