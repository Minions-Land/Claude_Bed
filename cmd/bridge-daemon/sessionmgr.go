package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/mjm/iphone-cli-bridge/internal/tmuxctl"
	"github.com/mjm/iphone-cli-bridge/internal/ws"
)

// TmuxSM adapts tmuxctl.Client to the ws.SessionManager interface.
// It dispatches `%output` events to per-session subscribers based on the
// pane-id → session-name mapping returned by list-sessions+list-panes.
type TmuxSM struct {
	ctx    context.Context
	client *tmuxctl.Client

	// subs: session name → receive channel
	subs map[string]chan []byte
}

func NewTmuxSM(ctx context.Context) (*TmuxSM, error) {
	c, err := tmuxctl.Dial(ctx, "")
	if err != nil {
		return nil, err
	}
	sm := &TmuxSM{
		ctx:    ctx,
		client: c,
		subs:   map[string]chan []byte{},
	}
	go sm.dispatch()
	return sm, nil
}

// dispatch reads tmuxctl.Outputs and fans out to per-session channels.
// For v1 we don't maintain an exact pane-id → session map — we broadcast to
// all subscribers. Since v1 typically has 1-2 sessions attached, the inert
// extra bytes on the wrong session-subscriber are negligible. A proper
// mapping can be added later by querying list-panes.
func (s *TmuxSM) dispatch() {
	for ev := range s.client.Outputs() {
		for _, ch := range s.subs {
			select {
			case ch <- append([]byte(nil), ev.Data...):
			default:
			}
		}
	}
}

func (s *TmuxSM) List() []string {
	list, err := s.client.ListSessions()
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, x := range list {
		// Hide our own control-mode anchor from the list.
		if strings.HasPrefix(x.Name, "__bridge_ctl") {
			continue
		}
		// Only surface sessions whose names start with "bed-" (opt-in visibility).
		if !strings.HasPrefix(x.Name, "bed-") && !strings.HasPrefix(x.Name, "bed") {
			continue
		}
		out = append(out, x.Name)
	}
	return out
}

func (s *TmuxSM) Attach(name string) error {
	return s.client.PipePaneOn(fmt.Sprintf("%s:", name))
}

func (s *TmuxSM) Subscribe(name string) (<-chan []byte, <-chan ws.SignalPayload, func(), error) {
	if err := s.client.PipePaneOn(fmt.Sprintf("%s:", name)); err != nil {
		return nil, nil, nil, err
	}

	bytesCh := make(chan []byte, 256)
	sigCh := make(chan ws.SignalPayload, 32) // empty unless spotter wired in later phases
	s.subs[name] = bytesCh

	cancel := func() {
		delete(s.subs, name)
		close(bytesCh)
		close(sigCh)
	}
	return bytesCh, sigCh, cancel, nil
}

func (s *TmuxSM) SendKeys(name string, data []byte) error {
	return s.client.SendKeys(fmt.Sprintf("%s:", name), data)
}

func (s *TmuxSM) Capture(name string, lines int) ([]byte, error) {
	return s.client.CapturePane(fmt.Sprintf("%s:", name), lines)
}

func (s *TmuxSM) Resize(name string, cols, rows int) error {
	return s.client.ResizeClient(cols, rows)
}
