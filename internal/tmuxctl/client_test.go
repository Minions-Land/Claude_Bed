package tmuxctl

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func requireTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
}

func TestListSessions(t *testing.T) {
	requireTmux(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	socket := t.TempDir() + "/tmux.sock"
	if out, err := exec.Command("tmux", "-S", socket, "new-session", "-d", "-s", "probe", "sleep 30").CombinedOutput(); err != nil {
		t.Fatalf("tmux new-session: %v: %s", err, out)
	}
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-S", socket, "kill-server").Run()
	})

	c, err := Dial(ctx, socket, "probe")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		list, err := c.ListSessions()
		if err == nil {
			for _, s := range list {
				if s.Name == "probe" {
					return
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("probe session not found")
}
