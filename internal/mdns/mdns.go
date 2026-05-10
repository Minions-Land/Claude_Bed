// Package mdns announces the daemon as `bridge.local` on `_bridge._tcp`.
package mdns

import (
	"context"

	"github.com/grandcat/zeroconf"
)

// Announce registers an mDNS service. The returned cancel func shuts it
// down. Call Announce again after a network change to re-advertise.
func Announce(ctx context.Context, port int, instance string) (func(), error) {
	server, err := zeroconf.Register(
		instance,
		"_bridge._tcp",
		"local.",
		port,
		[]string{"version=0.1.0"},
		nil,
	)
	if err != nil {
		return nil, err
	}
	go func() { <-ctx.Done(); server.Shutdown() }()
	return server.Shutdown, nil
}
