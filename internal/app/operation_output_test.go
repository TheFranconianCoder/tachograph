package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/gitflow"
)

func TestGitOperationOutputAPI(t *testing.T) {
	manager := gitflow.NewManager(gitflow.ManagerOptions{PreviewLimit: 32, DetailLimit: 256})
	defer manager.Close()

	started, err := manager.Submit("project", "commit", "/worktree", "", false, func(context.Context) (gitflow.Result, error) {
		return gitflow.Result{State: "succeeded", Output: strings.Repeat("line\n", 200)}, nil
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		operation, ok := manager.Operation(started.ID)
		if ok && operation.State == gitflow.OperationSucceeded {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	a := &App{log: discardAppLogger(), operations: manager}
	server := httptest.NewServer(a.handler())
	defer server.Close()

	get := func(query url.Values) (int, map[string]any) {
		t.Helper()
		response, err := testHTTPGet(t, server.URL+"/api/v1/git/operations/output?"+query.Encode())
		if err != nil {
			t.Fatalf("GET: %v", err)
		}
		defer response.Body.Close()
		var payload map[string]any
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatalf("decode: %v", err)
		}

		return response.StatusCode, payload
	}

	if status, _ := get(url.Values{}); status != http.StatusBadRequest {
		t.Errorf("missing id status = %d, want 400", status)
	}
	if status, _ := get(url.Values{"id": {"op_missing"}}); status != http.StatusNotFound {
		t.Errorf("unknown id status = %d, want 404", status)
	}
	status, payload := get(url.Values{"id": {started.ID}})
	if status != http.StatusOK {
		t.Fatalf("output status = %d: %v", status, payload)
	}
	if payload["truncated"] != true {
		t.Errorf("truncated = %v, want true", payload["truncated"])
	}
	output, _ := payload["output"].(string)
	if !strings.Contains(output, "(output truncated)") {
		t.Errorf("output = %q, want a truncation marker", output)
	}
}
