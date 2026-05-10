package pair

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/Minions-Land/Claude_Bed/internal/auth"
)

type Manager struct {
	reg    *auth.Registry
	now    func() time.Time
	mu     sync.Mutex
	nonces map[string]time.Time
}

func NewManager(reg *auth.Registry, now func() time.Time) *Manager {
	return &Manager{reg: reg, now: now, nonces: make(map[string]time.Time)}
}

func (m *Manager) IssueNonce(ttl time.Duration) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	n := hex.EncodeToString(b)
	m.mu.Lock()
	m.nonces[n] = m.now().Add(ttl)
	m.mu.Unlock()
	return n
}

func (m *Manager) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Nonce      string `json:"nonce"`
			DeviceName string `json:"device_name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", 400)
			return
		}

		m.mu.Lock()
		expiry, ok := m.nonces[body.Nonce]
		if ok {
			delete(m.nonces, body.Nonce)
		}
		m.mu.Unlock()

		if !ok {
			http.Error(w, "invalid nonce", 401)
			return
		}
		if m.now().After(expiry) {
			http.Error(w, "expired nonce", 401)
			return
		}

		token, devID, err := m.reg.Issue(body.DeviceName)
		if err != nil {
			http.Error(w, "issue failed", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": token, "device_id": devID})
	}
}
