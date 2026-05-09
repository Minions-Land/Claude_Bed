package ws

import "encoding/json"

type FrameType string

const (
	FrameAuth   FrameType = "auth"
	FrameList   FrameType = "list"
	FrameAttach FrameType = "attach"
	FrameKeys   FrameType = "keys"
	FrameResize FrameType = "resize"
	FrameDetach FrameType = "detach"

	FrameHello    FrameType = "hello"
	FrameSessions FrameType = "sessions"
	FrameStream   FrameType = "stream"
	FrameSignal   FrameType = "signal"
	FrameClosed   FrameType = "closed"
	FrameError    FrameType = "error"
)

type Frame struct {
	T       FrameType       `json:"t"`
	Token   string          `json:"token,omitempty"`
	Session string          `json:"session,omitempty"`
	View    string          `json:"view,omitempty"`
	Data    string          `json:"data,omitempty"`
	Bytes   string          `json:"bytes,omitempty"` // base64
	Replay  bool            `json:"replay,omitempty"`
	Cols    int             `json:"cols,omitempty"`
	Rows    int             `json:"rows,omitempty"`
	Version string          `json:"daemon_version,omitempty"`
	List    json.RawMessage `json:"list,omitempty"`
	Kind    string          `json:"kind,omitempty"`
	Meta    json.RawMessage `json:"meta,omitempty"`
	Code    string          `json:"code,omitempty"`
	Detail  string          `json:"detail,omitempty"`
	Reason  string          `json:"reason,omitempty"`
}

// SignalPayload is what SessionManager emits; server converts to Frame.Meta.
type SignalPayload struct {
	Kind string
	Meta map[string]string
}
