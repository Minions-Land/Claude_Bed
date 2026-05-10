package ws

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Minions-Land/Claude_Bed/internal/auth"
)

type fakeSM struct {
	stream chan []byte
	sigs   chan SignalPayload
	keys   chan []byte
}

func (f *fakeSM) List() []string                       { return []string{"bedroom"} }
func (f *fakeSM) Attach(name string) error             { return nil }
func (f *fakeSM) SendKeys(name string, data []byte) error {
	f.keys <- data
	return nil
}
func (f *fakeSM) Subscribe(name string) (<-chan []byte, <-chan SignalPayload, func(), error) {
	return f.stream, f.sigs, func() {}, nil
}

func TestAuthRequired(t *testing.T) {
	reg := auth.NewRegistry()
	tok, _, _ := reg.Issue("t")
	sm := &fakeSM{stream: make(chan []byte, 4), sigs: make(chan SignalPayload, 4), keys: make(chan []byte, 4)}
	srv := httptest.NewServer(NewHandler(reg, sm))
	defer srv.Close()
	u := "ws" + strings.TrimPrefix(srv.URL, "http")

	conn, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// Without auth, list should error.
	_ = conn.WriteJSON(Frame{T: FrameList})
	var resp Frame
	_ = conn.ReadJSON(&resp)
	if resp.T != FrameError || resp.Code != "unauth" {
		t.Fatalf("expected unauth error, got %+v", resp)
	}

	// Reconnect for auth path.
	conn2, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()

	_ = conn2.WriteJSON(Frame{T: FrameAuth, Token: tok})
	_ = conn2.ReadJSON(&resp)
	if resp.T != FrameHello {
		t.Fatalf("expected hello, got %+v", resp)
	}
	_ = conn2.WriteJSON(Frame{T: FrameList})
	_ = conn2.ReadJSON(&resp)
	if resp.T != FrameSessions {
		t.Fatalf("expected sessions, got %+v", resp)
	}
	var names []string
	_ = json.Unmarshal(resp.List, &names)
	if len(names) != 1 || names[0] != "bedroom" {
		t.Errorf("unexpected list %+v", names)
	}
}

func TestAttachStreamsBytes(t *testing.T) {
	reg := auth.NewRegistry()
	tok, _, _ := reg.Issue("t")
	sm := &fakeSM{stream: make(chan []byte, 4), sigs: make(chan SignalPayload, 4), keys: make(chan []byte, 4)}
	srv := httptest.NewServer(NewHandler(reg, sm))
	defer srv.Close()
	u := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, _, _ := websocket.DefaultDialer.Dial(u, nil)
	defer conn.Close()

	_ = conn.WriteJSON(Frame{T: FrameAuth, Token: tok})
	var f Frame
	_ = conn.ReadJSON(&f)
	_ = conn.WriteJSON(Frame{T: FrameAttach, Session: "bedroom"})

	sm.stream <- []byte("hello world")

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_ = conn.ReadJSON(&f)
	if f.T != FrameStream {
		t.Fatalf("expected stream, got %+v", f)
	}
	got, _ := base64.StdEncoding.DecodeString(f.Bytes)
	if string(got) != "hello world" {
		t.Errorf("payload mismatch: %q", got)
	}

	_ = conn.WriteJSON(Frame{T: FrameKeys, Session: "bedroom", Data: "ls\r"})
	select {
	case k := <-sm.keys:
		if string(k) != "ls\r" {
			t.Errorf("got keys %q", k)
		}
	case <-time.After(time.Second):
		t.Error("keys not delivered")
	}
}
