package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/history"
	"github.com/TheFranconianCoder/tachograph/internal/recorder"
	"github.com/TheFranconianCoder/tachograph/internal/watcher"
)

// A revert writes into the worktree without a watcher event. It must record the
// resulting snapshot immediately instead of waiting for the next cold poll.
func TestRevertTriggersSnapshotImmediately(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	project := filepath.Join(base, "project")
	worktree := filepath.Join(base, "worktree")

	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	testGit(t, project, "init", "-b", "main")
	testGit(t, project, "config", "user.name", "Test")
	testGit(t, project, "config", "user.email", "test@example.com")
	testGit(t, project, "config", "commit.gpgsign", "false")
	testWrite(t, filepath.Join(project, "keep.txt"), "keep\n")
	testGit(t, project, "add", "-A")
	testGit(t, project, "commit", "-m", "base")
	testGit(t, project, "worktree", "add", "-b", "feature", worktree)

	store := history.New(filepath.Join(base, "history"))
	historyRecorder, err := store.Ensure(ctx, worktree)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	testWrite(t, filepath.Join(worktree, "a.txt"), "one\n")
	if _, err := historyRecorder.Snapshot(ctx); err != nil {
		t.Fatalf("initial snapshot: %v", err)
	}
	testWrite(t, filepath.Join(worktree, "a.txt"), "two\n")
	snapshot, err := historyRecorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	supervisor := recorder.New(recorder.Options{
		Interval:    time.Hour,
		MaxInterval: time.Hour,
		Workers:     1,
		Log:         discardAppLogger(),
	})
	supervisor.Set(historyRecorder.Worktree.Path, historyRecorder)
	supervisor.SetCold(historyRecorder.Worktree.Path, true)
	go supervisor.Run(ctx)

	app := &App{
		historyStore: store,
		supervisor:   supervisor,
		log:          discardAppLogger(),
		lastActive:   make(map[string]time.Time),
		watchGroups:  make(map[string]*watchGroup),
	}

	body, err := json.Marshal(map[string]any{
		"path": historyRecorder.Worktree.Path,
		"from": snapshot.Hash,
		"to":   snapshot.Hash,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/revert", strings.NewReader(string(body)))
	response := httptest.NewRecorder()
	app.handleRevert(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	waitForApp(t, 5*time.Second, func() bool {
		status, ok := supervisor.Status(historyRecorder.Worktree.Path)

		return ok && status.Snapshots >= 1
	})
	if content, err := os.ReadFile(filepath.Join(worktree, "a.txt")); err != nil || string(content) != "one\n" {
		t.Fatalf("a.txt = %q, %v; want the reverted content", content, err)
	}
	if _, ok := app.lastActive[historyRecorder.Worktree.Path]; !ok {
		t.Error("revert did not mark the worktree active")
	}
}

func TestJSONResponsesAreNotCached(t *testing.T) {
	app := &App{}
	server := httptest.NewServer(app.handler())
	defer server.Close()

	response, err := testHTTPGet(t, server.URL+"/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("cache-control = %q, want no-store", response.Header.Get("Cache-Control"))
	}
}

func waitForApp(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met within timeout")
}

// Activating an idle worktree wakes the whole project watcher and triggers a
// snapshot attempt for every worktree in it. Only a worktree with changes
// records a snapshot; unchanged ones are a no-op.
func TestActivateWorktreeWakesProjectAndSnapshotsChangedWorktree(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	project := filepath.Join(base, "project")
	worktreeA := filepath.Join(base, "worktree-a")
	worktreeB := filepath.Join(base, "worktree-b")

	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	testGit(t, project, "init", "-b", "main")
	testGit(t, project, "config", "user.name", "Test")
	testGit(t, project, "config", "user.email", "test@example.com")
	testGit(t, project, "config", "commit.gpgsign", "false")
	testWrite(t, filepath.Join(project, "keep.txt"), "keep\n")
	testGit(t, project, "add", "-A")
	testGit(t, project, "commit", "-m", "base")
	testGit(t, project, "worktree", "add", "-b", "feature-a", worktreeA)
	testGit(t, project, "worktree", "add", "-b", "feature-b", worktreeB)

	store := history.New(filepath.Join(base, "history"))
	recorderA, err := store.Ensure(ctx, worktreeA)
	if err != nil {
		t.Fatalf("Ensure A: %v", err)
	}
	recorderB, err := store.Ensure(ctx, worktreeB)
	if err != nil {
		t.Fatalf("Ensure B: %v", err)
	}
	testWrite(t, filepath.Join(worktreeA, "a.txt"), "one\n")
	if _, err := recorderA.Snapshot(ctx); err != nil {
		t.Fatalf("initial snapshot A: %v", err)
	}
	testWrite(t, filepath.Join(worktreeB, "b.txt"), "one\n")
	if _, err := recorderB.Snapshot(ctx); err != nil {
		t.Fatalf("initial snapshot B: %v", err)
	}
	// Only B has a new change; A must not record a snapshot.
	testWrite(t, filepath.Join(worktreeB, "b.txt"), "two\n")

	supervisor := recorder.New(recorder.Options{
		Interval:    time.Hour,
		MaxInterval: time.Hour,
		Workers:     2,
		Log:         discardAppLogger(),
	})
	supervisor.Set(worktreeA, recorderA)
	supervisor.Set(worktreeB, recorderB)
	supervisor.SetCold(worktreeA, true)
	supervisor.SetCold(worktreeB, true)
	go supervisor.Run(ctx)

	app := &App{
		supervisor: supervisor,
		watchers:   watcher.NewManager(watcher.Options{}),
		log:        discardAppLogger(),
		lastActive: make(map[string]time.Time),
		watchGroups: map[string]*watchGroup{
			"project": {
				key:        "project",
				origin:     project,
				paths:      []string{worktreeA, worktreeB},
				hibernated: true,
			},
		},
		projects: []ProjectStatus{{
			Name:         "project",
			MainWorktree: project,
			Worktrees: []WorktreeStatus{
				{Path: project},
				{Path: worktreeA},
				{Path: worktreeB},
			},
		}},
	}

	body, err := json.Marshal(map[string]string{"path": worktreeA})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/worktrees/activate", strings.NewReader(string(body)))
	response := httptest.NewRecorder()
	app.handleActivateWorktree(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	waitForApp(t, 5*time.Second, func() bool {
		status, ok := supervisor.Status(worktreeB)

		return ok && status.Snapshots >= 1
	})
	time.Sleep(100 * time.Millisecond)
	if status, ok := supervisor.Status(worktreeA); !ok || status.Snapshots != 0 {
		t.Errorf("unchanged worktree A snapshots = %d (ok=%v), want 0", status.Snapshots, ok)
	}

	app.watchMu.Lock()
	hibernated := app.watchGroups["project"].hibernated
	app.watchMu.Unlock()
	if hibernated {
		t.Error("activate did not wake the project watch group")
	}
	if app.lastActive[worktreeA].IsZero() || app.lastActive[worktreeB].IsZero() {
		t.Error("activate did not mark every project worktree active")
	}
	if status, ok := supervisor.Status(worktreeA); !ok || status.State == "idle" {
		t.Errorf("worktree A state = %q (ok=%v), want an awake state", status.State, ok)
	}
}

func TestActivateWorktreeRejectsUnknownPausedAndEmptyRequests(t *testing.T) {
	supervisor := recorder.New(recorder.Options{Log: discardAppLogger()})
	app := &App{
		supervisor: supervisor,
		log:        discardAppLogger(),
		projects: []ProjectStatus{{
			Name:         "project",
			MainWorktree: "/repo",
			Worktrees:    []WorktreeStatus{{Path: "/repo"}},
		}},
	}

	post := func(body string) int {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/worktrees/activate", strings.NewReader(body))
		response := httptest.NewRecorder()
		app.handleActivateWorktree(response, request)

		return response.Code
	}
	if got := post(`{"path":""}`); got != http.StatusBadRequest {
		t.Errorf("empty path status = %d, want 400", got)
	}
	if got := post(`{"path":"/unknown"}`); got != http.StatusNotFound {
		t.Errorf("unknown path status = %d, want 404", got)
	}
	supervisor.Pause()
	if got := post(`{"path":"/repo"}`); got != http.StatusConflict {
		t.Errorf("paused status = %d, want 409", got)
	}
}
