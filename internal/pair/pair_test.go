package pair

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Minions-Land/Claude_Bed/internal/auth"
)

func TestPairFlow(t *testing.T) {
	reg := auth.NewRegistry()
	m := NewManager(reg, time.Now)
	nonce := m.IssueNonce(120 * time.Second)

	req := httptest.NewRequest("POST", "/pair",
		bytes.NewReader([]byte(`{"nonce":"`+nonce+`","device_name":"test"}`)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	m.Handler()(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Token    string `json:"token"`
		DeviceID string `json:"device_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Token == "" {
		t.Error("no token")
	}

	// Second use of same nonce fails
	req2 := httptest.NewRequest("POST", "/pair",
		bytes.NewReader([]byte(`{"nonce":"`+nonce+`","device_name":"test"}`)))
	w2 := httptest.NewRecorder()
	m.Handler()(w2, req2)
	if w2.Code == 200 {
		t.Error("nonce reuse should be rejected")
	}
}

func TestExpiredNonce(t *testing.T) {
	reg := auth.NewRegistry()
	fakeNow := time.Now()
	nowFn := func() time.Time { return fakeNow }
	m := NewManager(reg, nowFn)
	nonce := m.IssueNonce(1 * time.Second)

	fakeNow = fakeNow.Add(2 * time.Second)

	req := httptest.NewRequest("POST", "/pair",
		bytes.NewReader([]byte(`{"nonce":"`+nonce+`","device_name":"test"}`)))
	w := httptest.NewRecorder()
	m.Handler()(w, req)

	if w.Code == 200 {
		t.Error("expired nonce should be rejected")
	}
	// silence http import
	_ = http.StatusOK
}
