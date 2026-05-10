package main

import (
	"encoding/json"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"
)

// ctlRequest is what the menubar helper sends us.
type ctlRequest struct {
	Op string `json:"op"`
}

// ctlResponse is what we send back.
type ctlResponse struct {
	Enabled      bool   `json:"enabled"`
	ListenAddr   string `json:"listen_addr"`
	Sessions     int    `json:"sessions"`
	NonceForPair string `json:"nonce,omitempty"`
	PairHost     string `json:"pair_host,omitempty"`
	PairPort     int    `json:"pair_port,omitempty"`
	PairFP       string `json:"pair_fp,omitempty"`
}

func ctlSockPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "iphone-cli-bridge", "ctl.sock")
}

// serveCtl listens on a Unix domain socket at sockPath and calls handler
// for each request. Reinvocation is idempotent — the old socket is removed
// first.
func serveCtl(sockPath string, handler func(req ctlRequest) ctlResponse) {
	_ = os.MkdirAll(filepath.Dir(sockPath), 0700)
	_ = os.Remove(sockPath)
	l, err := net.Listen("unix", sockPath)
	if err != nil {
		log.Printf("ctl socket listen: %v", err)
		return
	}
	_ = os.Chmod(sockPath, 0600)
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go func(c net.Conn) {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			var req ctlRequest
			if err := json.NewDecoder(c).Decode(&req); err != nil {
				return
			}
			_ = json.NewEncoder(c).Encode(handler(req))
		}(c)
	}
}
