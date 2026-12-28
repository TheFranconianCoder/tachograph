package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWailsServiceInvokeStatus(t *testing.T) {
	instance := &App{
		cfg:      DefaultConfig(),
		tray:     &trayIcon{},
		projects: []ProjectStatus{},
		dirty:    newDirtyState(),
	}
	service := NewWailsService(instance)
	body, err := service.Invoke("GET", "/api/v1/status", "")
	if err != nil {
		t.Fatal(err)
	}
	var status Status
	if err := json.Unmarshal([]byte(body), &status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if status.Name != "Tachograph" && status.UptimeSeconds < 0 {
		t.Fatalf("unexpected status: %+v", status)
	}
	if _, err := service.Invoke("GET", "/api/v1/does-not-exist", ""); err == nil {
		t.Fatal("expected a missing-route error from the in-process bridge")
	}
}

func TestStdioWailsServiceForwardsRequests(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	service := NewStdioWailsService(func(method, path, body string) (string, error) {
		gotMethod = method
		gotPath = path
		gotBody = body

		return `{"ok":true}`, nil
	})
	body, err := service.Invoke("post", "/api/v1/scan?force=1", `{"root":"/tmp"}`)
	if err != nil {
		t.Fatal(err)
	}
	if body != `{"ok":true}` {
		t.Fatalf("body = %q", body)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/scan?force=1" || gotBody != `{"root":"/tmp"}` {
		t.Fatalf("request = %s %s %q", gotMethod, gotPath, gotBody)
	}
}

func TestStdioWailsServiceMapsErrors(t *testing.T) {
	service := NewStdioWailsService(func(string, string, string) (string, error) {
		return "", errors.New("invalid request")
	})
	_, err := service.Invoke("GET", "/api/v1/status", "")
	if err == nil || !strings.Contains(err.Error(), "invalid request") {
		t.Fatalf("error = %v, want validation message", err)
	}
	if _, err := service.Invoke("GET", "/not-api", ""); err == nil {
		t.Fatal("expected an unsupported path error")
	}
}

func TestGUIClientCorrelatesResponses(t *testing.T) {
	requestReader, requestWriter := io.Pipe()
	client := newGUIClient(requestWriter)
	result := make(chan string, 1)
	errs := make(chan error, 1)
	go func() {
		body, err := client.call("GET", "/api/v1/status", "")
		if err != nil {
			errs <- err

			return
		}
		result <- body
	}()
	scanner := bufio.NewScanner(requestReader)
	if !scanner.Scan() {
		t.Fatal("client did not write a request")
	}
	var request guiMessage
	if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	if request.Type != "request" || request.ID == 0 || request.Method != "GET" || request.Path != "/api/v1/status" {
		t.Fatalf("request = %+v", request)
	}
	if !client.resolve(guiMessage{Type: "response", ID: request.ID, OK: true, Body: `{"ok":true}`}) {
		t.Fatal("client did not resolve response")
	}
	select {
	case body := <-result:
		if body != `{"ok":true}` {
			t.Fatalf("body = %q", body)
		}
	case err := <-errs:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("client did not return")
	}
	client.close(errors.New("supervisor disconnected"))
	if _, err := client.call("GET", "/api/v1/status", ""); err == nil || !strings.Contains(err.Error(), "disconnected") {
		t.Fatalf("closed client error = %v", err)
	}
}

func TestGUIStatusLineCarriesStatus(t *testing.T) {
	line := guiStatusLine(Status{Name: "Tachograph", Lifecycle: "ready"})
	var message guiMessage
	if err := json.Unmarshal([]byte(line), &message); err != nil {
		t.Fatalf("decode status line: %v", err)
	}
	if message.Type != "status" || message.Status == nil || message.Status.Name != "Tachograph" {
		t.Fatalf("message = %+v", message)
	}
}
