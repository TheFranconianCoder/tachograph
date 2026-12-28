//go:build !windows

package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGUIProcessExchangesRequestsOverStdio(t *testing.T) {
	output := filepath.Join(t.TempDir(), "output.txt")
	t.Setenv("TACHOGRAPH_TEST_OUTPUT", output)
	script := filepath.Join(t.TempDir(), "fake-gui")
	contents := `#!/bin/sh
printf 'args=%s\n' "$*" > "$TACHOGRAPH_TEST_OUTPUT"
printf 'env=%s\n' "$TACHOGRAPH_TRAY" >> "$TACHOGRAPH_TEST_OUTPUT"
printf 'api_url=%s\n' "${TACHOGRAPH_API_URL:-unset}" >> "$TACHOGRAPH_TEST_OUTPUT"
IFS= read -r line
printf 'focus=%s\n' "$line" >> "$TACHOGRAPH_TEST_OUTPUT"
printf '{"type":"request","id":42,"method":"GET","path":"/api/v1/status","body":""}\n'
IFS= read -r reply
printf 'reply=%s\n' "$reply" >> "$TACHOGRAPH_TEST_OUTPUT"
`
	if err := os.WriteFile(script, []byte(contents), 0o755); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	exited := make(chan struct{}, 1)
	requests := make(chan RPCRequest, 1)
	process := NewGUIProcess(script, func(request RPCRequest) (string, error) {
		requests <- request

		return `{"ok":true}`, nil
	}, func() {
		started <- struct{}{}
	}, func() {
		exited <- struct{}{}
	})
	process.Open()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("GUI process did not start")
	}
	for range 100 {
		if process.Running() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := process.Send(`{"type":"focus"}`); err != nil {
		t.Fatal(err)
	}
	select {
	case request := <-requests:
		if request.Method != "GET" || request.Path != "/api/v1/status" {
			t.Fatalf("request = %+v", request)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("GUI process did not send an API request")
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("GUI process did not exit")
	}
	if process.Running() {
		t.Fatal("GUI process still reported as running after exit")
	}
	blob, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	text := string(blob)
	for _, want := range []string{
		"args=--gui\n",
		"env=1\n",
		"api_url=unset\n",
		`focus={"type":"focus"}`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
	replyLine := ""
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "reply=") {
			replyLine = strings.TrimPrefix(line, "reply=")
		}
	}
	var response RPCResponse
	if err := json.Unmarshal([]byte(replyLine), &response); err != nil {
		t.Fatalf("decode reply %q: %v", replyLine, err)
	}
	if response.Type != MessageResponse || response.ID != 42 || !response.OK || response.Body != `{"ok":true}` {
		t.Fatalf("response = %+v", response)
	}
}

func TestGUIProcessReportsRequestErrors(t *testing.T) {
	output := filepath.Join(t.TempDir(), "output.txt")
	t.Setenv("TACHOGRAPH_TEST_OUTPUT", output)
	script := filepath.Join(t.TempDir(), "fake-gui")
	contents := `#!/bin/sh
printf '{"type":"request","id":7,"method":"GET","path":"/api/v1/status","body":""}\n'
IFS= read -r reply
printf 'reply=%s\n' "$reply" > "$TACHOGRAPH_TEST_OUTPUT"
`
	if err := os.WriteFile(script, []byte(contents), 0o755); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{}, 1)
	process := NewGUIProcess(script, func(RPCRequest) (string, error) {
		return "", os.ErrInvalid
	}, nil, func() {
		exited <- struct{}{}
	})
	process.Open()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("GUI process did not exit")
	}
	blob, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var response RPCResponse
	line := strings.TrimPrefix(strings.TrimSpace(string(blob)), "reply=")
	if err := json.Unmarshal([]byte(line), &response); err != nil {
		t.Fatalf("decode reply %q: %v", line, err)
	}
	if response.ID != 7 || response.OK || response.Error != os.ErrInvalid.Error() {
		t.Fatalf("response = %+v", response)
	}
}
