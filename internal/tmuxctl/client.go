package tmuxctl

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

type Client struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader

	mu      sync.Mutex
	pending chan reply
	outputs chan Output
	events  chan Event
	closed  chan struct{}
}

type reply struct {
	body []string
	err  error
}

type Output struct {
	Pane string
	Data []byte
}

type Event struct {
	Type    string // "session-closed" | "sessions-changed" | "exit"
	Session string
}

// Dial starts `tmux -C attach-session -t <target>` and begins reading control
// protocol. One tmux -C client is attached to exactly one tmux session; the
// resulting stream of %output messages corresponds to that session's panes.
//
// To observe multiple sessions concurrently, call Dial once per session.
//
// If target is empty, the client uses `tmux -C attach-session` (attaches to
// the most recent session, whatever it is — only useful if you have exactly
// one session).
func Dial(ctx context.Context, socket, target string) (*Client, error) {
	args := []string{}
	if socket != "" {
		args = append(args, "-S", socket)
	}
	args = append(args, "-C", "attach-session")
	if target != "" {
		args = append(args, "-t", target)
	}
	c := exec.CommandContext(ctx, "tmux", args...)
	stdin, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}

	cl := &Client{
		cmd:     c,
		stdin:   stdin,
		stdout:  bufio.NewReaderSize(stdout, 1<<20),
		outputs: make(chan Output, 256),
		events:  make(chan Event, 32),
		closed:  make(chan struct{}),
	}
	go cl.readLoop()
	return cl, nil
}

// readLoop parses tmux control mode lines.
// Control protocol reference: https://github.com/tmux/tmux/wiki/Control-Mode
//
//	%begin <time> <num> <flags>
//	... reply body lines ...
//	%end <time> <num> <flags>           or   %error <time> <num> <flags>
//	%output <pane-id> <escaped bytes>
//	%session-closed $N
//	%sessions-changed
//	%exit [reason]
func (c *Client) readLoop() {
	defer close(c.closed)
	var inBlock bool
	var blockLines []string

	for {
		line, err := c.stdout.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")

		switch {
		case strings.HasPrefix(line, "%begin"):
			inBlock = true
			blockLines = nil
		case strings.HasPrefix(line, "%end"):
			inBlock = false
			c.deliver(reply{body: blockLines})
		case strings.HasPrefix(line, "%error"):
			inBlock = false
			c.deliver(reply{body: blockLines, err: errors.New(strings.Join(blockLines, "\n"))})
		case strings.HasPrefix(line, "%output"):
			parts := strings.SplitN(line, " ", 3)
			if len(parts) == 3 {
				select {
				case c.outputs <- Output{Pane: parts[1], Data: unescape(parts[2])}:
				default:
				}
			}
		case strings.HasPrefix(line, "%session-closed"):
			parts := strings.Fields(line)
			sess := ""
			if len(parts) >= 2 {
				sess = strings.TrimPrefix(parts[1], "$")
			}
			select {
			case c.events <- Event{Type: "session-closed", Session: sess}:
			default:
			}
		case strings.HasPrefix(line, "%sessions-changed"):
			select {
			case c.events <- Event{Type: "sessions-changed"}:
			default:
			}
		case strings.HasPrefix(line, "%exit"):
			select {
			case c.events <- Event{Type: "exit"}:
			default:
			}
		default:
			if inBlock {
				blockLines = append(blockLines, line)
			}
		}
	}
}

func (c *Client) deliver(r reply) {
	c.mu.Lock()
	ch := c.pending
	c.pending = nil
	c.mu.Unlock()
	if ch != nil {
		ch <- r
	}
}

// unescape decodes tmux's octal-escaped output bytes of the form \NNN.
// Bytes outside the escape ranges are passed through.
func unescape(s string) []byte {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) &&
			isOctal(s[i+1]) && isOctal(s[i+2]) && isOctal(s[i+3]) {
			var v int
			fmt.Sscanf(s[i+1:i+4], "%o", &v)
			out = append(out, byte(v))
			i += 3
			continue
		}
		out = append(out, s[i])
	}
	return out
}

func isOctal(b byte) bool { return b >= '0' && b <= '7' }

func (c *Client) sendCommand(cmd string) ([]string, error) {
	ch := make(chan reply, 1)
	c.mu.Lock()
	c.pending = ch
	c.mu.Unlock()
	if _, err := fmt.Fprintln(c.stdin, cmd); err != nil {
		return nil, err
	}
	r := <-ch
	return r.body, r.err
}

// Outputs returns the async PTY output channel. All sessions' bytes appear
// here once their pane has pipe-pane turned on.
func (c *Client) Outputs() <-chan Output { return c.outputs }

// Events returns the async event channel (session-closed, sessions-changed).
func (c *Client) Events() <-chan Event { return c.events }

func (c *Client) Close() error {
	_ = c.stdin.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	<-c.closed
	return nil
}
