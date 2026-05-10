package ws

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"

	"github.com/Minions-Land/Claude_Bed/internal/auth"
)

// SessionManager is what the WS handler needs from tmux.
type SessionManager interface {
	List() []string
	Attach(name string) error
	Subscribe(name string) (<-chan []byte, <-chan SignalPayload, func(), error)
	SendKeys(name string, data []byte) error
}

// Replayer is optional: if the concrete SessionManager implements it, attach
// will first send a replay of scrollback.
type Replayer interface {
	Capture(name string, lines int) ([]byte, error)
}

// Closer is optional: emits session names when tmux kills them externally.
type Closer interface {
	Closed() <-chan string
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true }, // LAN only; token gates access
}

func NewHandler(reg *auth.Registry, sm SessionManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		go handleConn(c, reg, sm)
	}
}

func handleConn(c *websocket.Conn, reg *auth.Registry, sm SessionManager) {
	defer c.Close()

	var (
		authed  bool
		writeMu sync.Mutex
		subs    = map[string]func(){}
		closeWatchers = map[string]struct{}{}
	)

	write := func(f Frame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return c.WriteJSON(f)
	}

	cleanup := func() {
		for _, cancel := range subs {
			cancel()
		}
	}
	defer cleanup()

	for {
		var f Frame
		if err := c.ReadJSON(&f); err != nil {
			return
		}

		if !authed && f.T != FrameAuth {
			_ = write(Frame{T: FrameError, Code: "unauth"})
			return
		}

		switch f.T {
		case FrameAuth:
			if _, ok := reg.Verify(f.Token); ok {
				authed = true
				_ = write(Frame{T: FrameHello, Version: "0.1.0"})
			} else {
				_ = write(Frame{T: FrameError, Code: "unauth"})
				return
			}

		case FrameList:
			b, _ := json.Marshal(sm.List())
			_ = write(Frame{T: FrameSessions, List: b})

		case FrameAttach:
			ch, sigs, cancel, err := sm.Subscribe(f.Session)
			if err != nil {
				_ = write(Frame{T: FrameError, Code: "no_session", Detail: err.Error()})
				continue
			}
			subs[f.Session] = cancel
			name := f.Session

			// Replay scrollback first if supported.
			if rp, ok := sm.(Replayer); ok {
				if snap, err := rp.Capture(name, 3000); err == nil && len(snap) > 0 {
					_ = write(Frame{
						T:       FrameStream,
						Session: name,
						Bytes:   base64.StdEncoding.EncodeToString(snap),
						Replay:  true,
					})
				}
			}

			go func() {
				for data := range ch {
					_ = write(Frame{
						T:       FrameStream,
						Session: name,
						Bytes:   base64.StdEncoding.EncodeToString(data),
					})
				}
			}()
			go func() {
				for sg := range sigs {
					meta, _ := json.Marshal(sg.Meta)
					_ = write(Frame{
						T:       FrameSignal,
						Session: name,
						Kind:    sg.Kind,
						Meta:    meta,
					})
				}
			}()

			// Hook up closed events from the daemon if supported.
			if cl, ok := sm.(Closer); ok {
				if _, already := closeWatchers[name]; !already {
					closeWatchers[name] = struct{}{}
					closedCh := cl.Closed()
					go func(want string) {
						for got := range closedCh {
							if got == want {
								_ = write(Frame{T: FrameClosed, Session: want, Reason: "killed_externally"})
							}
						}
					}(name)
				}
			}

		case FrameKeys:
			_ = sm.SendKeys(f.Session, []byte(f.Data))

		case FrameResize:
			// best-effort
			if rs, ok := sm.(interface {
				Resize(name string, cols, rows int) error
			}); ok {
				_ = rs.Resize(f.Session, f.Cols, f.Rows)
			}

		case FrameDetach:
			if cancel, ok := subs[f.Session]; ok {
				cancel()
				delete(subs, f.Session)
			}
		}
	}
}
