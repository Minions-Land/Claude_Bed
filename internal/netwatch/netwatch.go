// Package netwatch polls the set of non-loopback IPv4 addresses and fires
// a callback when it changes. Used to re-advertise mDNS on Wi-Fi switches.
package netwatch

import (
	"context"
	"net"
	"sort"
	"strings"
	"time"
)

// Watch polls every 5s. Call from a goroutine; returns when ctx is done.
func Watch(ctx context.Context, onChange func(ips []string)) {
	last := snapshot()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			cur := snapshot()
			if !eq(last, cur) {
				last = cur
				onChange(cur)
			}
		}
	}
}

func snapshot() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&(net.FlagLoopback|net.FlagUp) != net.FlagUp {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				if v4 := ipn.IP.To4(); v4 != nil {
					out = append(out, v4.String())
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func eq(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }
