package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"

	"github.com/Minions-Land/Claude_Bed/internal/tmuxctl"
	"github.com/Minions-Land/Claude_Bed/internal/ws"
)

// TmuxSM adapts tmux to the ws.SessionManager interface.
//
// Design: one `tmux -C attach-session -t <target>` control client per
// observed session. Listing sessions is done with a one-off `tmux list-sessions`
// (no persistent connection needed). This matches tmux's semantics that
// %output messages flow for whichever session the control client is attached
// to.
type TmuxSM struct {
	ctx context.Context

	mu      sync.Mutex
	clients map[string]*sessionClient // session name → dedicated control client
}

type sessionClient struct {
	client  *tmuxctl.Client
	bytesCh chan []byte
	sigCh   chan ws.SignalPayload
	cancel  context.CancelFunc
	refs    int
}

func NewTmuxSM(ctx context.Context) (*TmuxSM, error) {
	// Verify tmux is reachable.
	if err := exec.CommandContext(ctx, "tmux", "-V").Run(); err != nil {
		return nil, fmt.Errorf("tmux not available: %w", err)
	}
	return &TmuxSM{
		ctx:     ctx,
		clients: map[string]*sessionClient{},
	}, nil
}

// List returns session names starting with "bed-" (opt-in visibility).
func (s *TmuxSM) List() []string {
	out, err := exec.CommandContext(s.ctx, "tmux", "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "bed-") && !strings.HasPrefix(line, "bed") {
			continue
		}
		names = append(names, line)
	}
	return names
}

func (s *TmuxSM) Attach(name string) error { return nil } // no-op — subscribe is where work happens

// Subscribe starts a per-session tmuxctl client if not already running, and
// returns a byte channel fed by that client's %output events.
func (s *TmuxSM) Subscribe(name string) (<-chan []byte, <-chan ws.SignalPayload, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sc, ok := s.clients[name]
	if !ok {
		cctx, cancel := context.WithCancel(s.ctx)
		c, err := tmuxctl.Dial(cctx, "", name)
		if err != nil {
			cancel()
			return nil, nil, nil, err
		}
		sc = &sessionClient{
			client:  c,
			bytesCh: make(chan []byte, 256),
			sigCh:   make(chan ws.SignalPayload, 32),
			cancel:  cancel,
		}
		go func() {
			for ev := range c.Outputs() {
				// Copy to avoid ownership issues across goroutines.
				buf := append([]byte(nil), ev.Data...)
				select {
				case sc.bytesCh <- buf:
				default:
					// drop if consumer is slow — better than blocking PTY
				}
			}
		}()
		s.clients[name] = sc
	}
	sc.refs++

	// Hand back references to the shared channels. We do not close them on
	// cancel so other subscribers aren't affected.
	cleanup := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		sc.refs--
		if sc.refs <= 0 {
			sc.cancel()
			_ = sc.client.Close()
			close(sc.bytesCh)
			close(sc.sigCh)
			delete(s.clients, name)
		}
	}
	return sc.bytesCh, sc.sigCh, cleanup, nil
}

func (s *TmuxSM) SendKeys(name string, data []byte) error {
	s.mu.Lock()
	sc, ok := s.clients[name]
	s.mu.Unlock()
	if ok && sc.client != nil {
		return sc.client.SendKeys(name+":", data)
	}
	// No attached control client — fall back to a one-off send-keys.
	args := []string{"send-keys", "-t", name + ":", "-H"}
	for _, b := range data {
		args = append(args, fmt.Sprintf("%02x", b))
	}
	return exec.CommandContext(s.ctx, "tmux", args...).Run()
}

func (s *TmuxSM) Capture(name string, lines int) ([]byte, error) {
	// One-off capture — cheaper than going through control mode for a snapshot.
	out, err := exec.CommandContext(s.ctx, "tmux",
		"capture-pane", "-p", "-t", name+":", "-S", fmt.Sprintf("-%d", lines), "-e").Output()
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *TmuxSM) Resize(name string, cols, rows int) error {
	s.mu.Lock()
	sc, ok := s.clients[name]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	return sc.client.ResizeClient(cols, rows)
}
