package desktop

// Message types exchanged over the GUI child's stdio pipes. The supervisor
// writes commands and API responses to the child's stdin; the child writes API
// requests to its stdout.
const (
	MessageRequest  = "request"
	MessageResponse = "response"
	MessageFocus    = "focus"
)

// MaxMessageSize is the scanner buffer limit for one protocol frame. Large Git
// graphs can exceed the default 64 KiB line buffer.
const MaxMessageSize = 64 * 1024 * 1024

// RPCRequest is one newline-delimited API request emitted by the GUI child.
type RPCRequest struct {
	Type   string `json:"type"`
	ID     uint64 `json:"id"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   string `json:"body,omitempty"`
}

// GUIEvent is one newline-delimited lifecycle event emitted by the GUI child
// for the tray supervisor (for example an updater restart handoff).
type GUIEvent struct {
	Event string `json:"event"`
	Count int    `json:"count,omitempty"`
}

// RPCResponse is one newline-delimited API response written by the supervisor.
type RPCResponse struct {
	Type  string `json:"type"`
	ID    uint64 `json:"id"`
	OK    bool   `json:"ok"`
	Body  string `json:"body,omitempty"`
	Error string `json:"error,omitempty"`
}
