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
	tok := flag.String("t", "", "token")
	flag.Parse()
	u := url.URL{Scheme: "wss", Host: "localhost:7823", Path: "/ws"}
	d := websocket.Dialer{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	c, _, err := d.Dial(u.String(), nil)
	if err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
	defer c.Close()
	c.WriteJSON(Frame{T: "auth", Token: *tok})
	c.WriteJSON(Frame{T: "list"})
	c.WriteJSON(Frame{T: "attach", Session: "bed-probe"})
	c.SetReadDeadline(time.Now().Add(8 * time.Second))
	for i := 0; i < 12; i++ {
		var f Frame
		if err := c.ReadJSON(&f); err != nil { fmt.Fprintln(os.Stderr, err); return }
		switch f.T {
		case "hello":      fmt.Println("HELLO")
		case "sessions":   fmt.Println("SESSIONS:", string(f.List))
		case "stream":
			b, _ := base64.StdEncoding.DecodeString(f.Bytes)
			tag := "LIVE"
			if f.Replay { tag = "REPLAY" }
			fmt.Printf("STREAM[%s/%s/%dB]=%q\n", f.Session, tag, len(b), string(b))
		case "error":      fmt.Println("ERROR:", f.Code)
		default:           fmt.Printf("FRAME %+v\n", f)
		}
	}
}
