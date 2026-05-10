package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/Minions-Land/Claude_Bed/internal/auth"
	"github.com/Minions-Land/Claude_Bed/internal/certs"
	"github.com/Minions-Land/Claude_Bed/internal/mdns"
	"github.com/Minions-Land/Claude_Bed/internal/netwatch"
	"github.com/Minions-Land/Claude_Bed/internal/pair"
	"github.com/Minions-Land/Claude_Bed/internal/state"
	"github.com/Minions-Land/Claude_Bed/internal/ws"
)

const version = "0.1.0-dev"

func configDir() string {
	h, _ := os.UserHomeDir()
	d := filepath.Join(h, ".config", "iphone-cli-bridge")
	_ = os.MkdirAll(d, 0700)
	return d
}

func lanIPs() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 {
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
	return out
}

func firstLAN() string {
	ips := lanIPs()
	if len(ips) > 0 {
		return ips[0]
	}
	return "127.0.0.1"
}

func main() {
	fmt.Fprintf(os.Stderr, "bridge-daemon %s\n", version)

	cdir := configDir()
	stPath := filepath.Join(cdir, "state.json")
	st, err := state.Load(stPath)
	if err != nil {
		log.Fatalf("load state: %v", err)
	}

	certPath := filepath.Join(cdir, "cert.pem")
	keyPath := filepath.Join(cdir, "key.pem")
	if _, err := os.Stat(certPath); os.IsNotExist(err) {
		hosts := append([]string{"bridge.local", "localhost"}, lanIPs()...)
		if err := certs.Generate(certPath, keyPath, hosts); err != nil {
			log.Fatalf("gen cert: %v", err)
		}
	}
	fp, _ := certs.Fingerprint(certPath)
	log.Printf("cert fingerprint (compare first 12 chars in Safari): %s", fp[:12])

	reg := auth.NewRegistry()
	pm := pair.NewManager(reg, time.Now)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sm, err := NewTmuxSM(ctx)
	if err != nil {
		log.Fatalf("tmux: %v (is tmux installed? brew install tmux)", err)
	}

	mux := http.NewServeMux()
	mux.Handle("/ws", ws.NewHandler(reg, sm))
	mux.HandleFunc("/pair", pm.Handler())
	mux.HandleFunc("/pair/qr", func(w http.ResponseWriter, r *http.Request) {
		nonce := pm.IssueNonce(120 * time.Second)
		payload := map[string]any{
			"host":  firstLAN(),
			"port":  st.Port,
			"nonce": nonce,
			"fp":    fp,
		}
		b, _ := json.Marshal(payload)
		png, _ := qrcode.Encode(string(b), qrcode.Medium, 512)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	})
	mux.HandleFunc("/pair/json", func(w http.ResponseWriter, r *http.Request) {
		nonce := pm.IssueNonce(120 * time.Second)
		payload := map[string]any{
			"host":  firstLAN(),
			"port":  st.Port,
			"nonce": nonce,
			"fp":    fp,
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	})
	mux.Handle("/", http.FileServer(http.Dir("pwa")))

	addr := fmt.Sprintf("0.0.0.0:%d", st.Port)
	srv := &http.Server{
		Addr:      addr,
		Handler:   mux,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}

	go func() {
		log.Printf("listening on https://%s", addr)
		log.Printf("LAN IPs: %v", lanIPs())
		if err := srv.ListenAndServeTLS(certPath, keyPath); err != http.ErrServerClosed {
			log.Fatalf("serve: %v", err)
		}
	}()

	// mDNS: advertise as `bridge.local` (so iPhones can connect even when
	// Wi-Fi DHCP changes the Mac's IP). Re-announce on interface changes.
	var (
		mdnsStop context.CancelFunc
	)
	restartMDNS := func() {
		if mdnsStop != nil {
			mdnsStop()
		}
		mctx, mcancel := context.WithCancel(context.Background())
		mdnsStop = mcancel
		if _, err := mdns.Announce(mctx, st.Port, "iphone-cli-bridge"); err != nil {
			log.Printf("mDNS announce failed (non-fatal): %v", err)
		} else {
			log.Println("mDNS announced as bridge.local")
		}
	}
	restartMDNS()
	defer func() {
		if mdnsStop != nil {
			mdnsStop()
		}
	}()
	go netwatch.Watch(ctx, func(ips []string) {
		log.Printf("network change: LAN IPs now %v — re-announcing mDNS", ips)
		restartMDNS()
	})

	// Unix-domain control socket for the menubar helper.
	go serveCtl(ctlSockPath(), func(req ctlRequest) ctlResponse {
		resp := ctlResponse{
			Enabled:    st.Enabled,
			ListenAddr: addr,
			Sessions:   len(sm.List()),
		}
		if req.Op == "pair" {
			resp.NonceForPair = pm.IssueNonce(120 * time.Second)
			resp.PairHost = firstLAN()
			resp.PairPort = st.Port
			resp.PairFP = fp
		}
		return resp
	})

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("shutting down")
	_ = srv.Close()
}
