// Package spotter observes a byte stream from a tmux pane and emits
// structured Signal messages when it recognizes high-value TUI patterns
// (fenced code blocks, claude/codex permission prompts).
//
// It is a pure pass-through: bytes are only READ, never mutated or dropped.
// The raw view still sees the unmodified stream; chat view uses the signals
// to render inline cards next to the streaming text.
package spotter

type Signal struct {
	Kind string            // "code_block" | "permission"
	Meta map[string]string // detector-specific fields
}

// Spotter consumes a stream of PTY bytes and emits Signal messages when it
// identifies patterns.
type Spotter interface {
	// Feed pushes bytes through the spotter. Returns any signals detected.
	Feed(chunk []byte) []Signal
	// Reset clears internal buffers (call on detach or when a session is killed).
	Reset()
}

// New returns a composite spotter running all detectors.
func New() Spotter {
	return &composite{
		detectors: []detector{
			newCodeBlockDetector(),
			newPermissionDetector(),
		},
	}
}

type detector interface {
	feed(chunk []byte) []Signal
	reset()
}

type composite struct{ detectors []detector }

func (c *composite) Feed(chunk []byte) []Signal {
	var out []Signal
	for _, d := range c.detectors {
		out = append(out, d.feed(chunk)...)
	}
	return out
}

func (c *composite) Reset() {
	for _, d := range c.detectors {
		d.reset()
	}
}
