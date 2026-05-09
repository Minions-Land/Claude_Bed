package tmuxctl

import (
	"fmt"
	"strconv"
	"strings"
)

type Session struct {
	Name     string
	Windows  int
	Attached bool
}

func (c *Client) ListSessions() ([]Session, error) {
	lines, err := c.sendCommand(`list-sessions -F "#{session_name}|#{session_windows}|#{session_attached}"`)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, l := range lines {
		parts := strings.SplitN(l, "|", 3)
		if len(parts) != 3 {
			continue
		}
		w, _ := strconv.Atoi(parts[1])
		a, _ := strconv.Atoi(parts[2])
		out = append(out, Session{Name: parts[0], Windows: w, Attached: a > 0})
	}
	return out, nil
}

// PipePaneOn attaches a pipe to the pane so `%output` events start flowing.
// target format: "session:" (first window, first pane) or "session:win.pane".
func (c *Client) PipePaneOn(target string) error {
	_, err := c.sendCommand(fmt.Sprintf(`pipe-pane -o -t %s`, target))
	return err
}

// CapturePane returns the last `lines` rows of scrollback for target.
// ANSI escapes are included (we pass -e).
func (c *Client) CapturePane(target string, lines int) ([]byte, error) {
	body, err := c.sendCommand(fmt.Sprintf(`capture-pane -p -t %s -S -%d -e`, target, lines))
	if err != nil {
		return nil, err
	}
	return []byte(strings.Join(body, "\n")), nil
}

// SendKeys sends raw bytes to the pane using `-H` (hex) so we don't have to
// worry about shell-quoting special characters.
func (c *Client) SendKeys(target string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	var sb strings.Builder
	sb.WriteString(`send-keys -t `)
	sb.WriteString(target)
	sb.WriteString(` -H`)
	for _, b := range data {
		fmt.Fprintf(&sb, ` %02x`, b)
	}
	_, err := c.sendCommand(sb.String())
	return err
}

// ResizeClient updates the control client's requested size.
func (c *Client) ResizeClient(cols, rows int) error {
	_, err := c.sendCommand(fmt.Sprintf(`refresh-client -C %d,%d`, cols, rows))
	return err
}
