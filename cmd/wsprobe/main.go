package main

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"time"

	"github.com/gorilla/websocket"
)

// Small debugging client that mimics the PWA: auth → list → attach → read a few frames.
// go run ./cmd/wsprobe -t <TOKEN> -s <SESSION>

type Frame struct {
	T       string          `json:"t"`
	Token   string          `json:"token,omitempty"`
	Session string          `json:"session,omitempty"`
	Data    string          `json:"data,omitempty"`
	Bytes   string          `json:"bytes,omitempty"`
	List    json.RawMessage `json:"list,omitempty"`
	Replay  bool            `json:"replay,omitempty"`
	Code    string          `json:"code,omitempty"`
}

func main() {
	tok := flag.String("t", "", "bearer token")
	session := flag.String("s", "", "session to attach")
	host := flag.String("h", "localhost:7823", "host:port")
	frames := flag.Int("n", 10, "number of frames to read after attach")
	flag.Parse()
	u := url.URL{Scheme: "wss", Host: *host, Path: "/ws"}
	d := websocket.Dialer{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	c, _, err := d.Dial(u.String(), nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dial:", err)
		os.Exit(1)
	}
	defer c.Close()
	_ = c.WriteJSON(Frame{T: "auth", Token: *tok})
	_ = c.WriteJSON(Frame{T: "list"})
	if *session != "" {
		_ = c.WriteJSON(Frame{T: "attach", Session: *session})
	}
	c.SetReadDeadline(time.Now().Add(15 * time.Second))
	for i := 0; i < *frames; i++ {
		var f Frame
		if err := c.ReadJSON(&f); err != nil {
			fmt.Fprintln(os.Stderr, "read:", err)
			return
		}
		switch f.T {
		case "hello":
			fmt.Println("HELLO")
		case "sessions":
			fmt.Println("SESSIONS:", string(f.List))
		case "stream":
			b, _ := base64.StdEncoding.DecodeString(f.Bytes)
			tag := "LIVE"
			if f.Replay {
				tag = "REPLAY"
			}
			fmt.Printf("STREAM[%s/%s/%dB]=%q\n", f.Session, tag, len(b), string(b))
		case "error":
			fmt.Println("ERROR:", f.Code)
		default:
			fmt.Printf("FRAME %+v\n", f)
		}
	}
}
