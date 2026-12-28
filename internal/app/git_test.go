package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/gitflow"
	"github.com/TheFranconianCoder/tachograph/internal/history"
	"github.com/TheFranconianCoder/tachograph/internal/recorder"
	"github.com/TheFranconianCoder/tachograph/internal/snapshotgate"
)

func TestGitReadAPI(t *testing.T) {
	repo := testGitRepo(t)
	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)

	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	server := httptest.NewServer(a.handler())
	defer server.Close()

	get := func(path string, query url.Values) (int, map[string]any) {
		t.Helper()
		response, err := testHTTPGet(t, server.URL+path+"?"+query.Encode())
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer response.Body.Close()
		var payload map[string]any
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}

		return response.StatusCode, payload
	}

	status, inventory := get("/api/v1/git", url.Values{"project": {id}})
	if status != http.StatusOK {
		t.Fatalf("inventory status = %d: %v", status, inventory)
	}
	project, _ := inventory["project"].(map[string]any)
	if project["id"] != id || project["name"] == "" {
		t.Errorf("project = %v", project)
	}

	status, graph := get("/api/v1/git/graph", url.Values{"project": {id}, "limit": {"10"}})
	if status != http.StatusOK {
		t.Fatalf("graph status = %d: %v", status, graph)
	}
	if commits, _ := graph["commits"].([]any); len(commits) < 2 {
		t.Errorf("graph commits = %v", graph["commits"])
	}

	status, compare := get("/api/v1/git/compare", url.Values{
		"project": {id}, "base": {"main"}, "head": {"feature"}, "mode": {"feature"},
	})
	if status != http.StatusOK {
		t.Fatalf("compare status = %d: %v", status, compare)
	}
	if compare["ahead"] != float64(1) {
		t.Errorf("ahead = %v, want 1", compare["ahead"])
	}

	head := strings.TrimSpace(testGit(t, repo, "rev-parse", "feature"))
	status, detail := get("/api/v1/git/commit", url.Values{"project": {id}, "hash": {head}})
	if status != http.StatusOK || detail["subject"] != "feature work" {
		t.Fatalf("commit status = %d: %v", status, detail)
	}

	if status, _ := get("/api/v1/git/graph", url.Values{"project": {"000000000000"}}); status != http.StatusNotFound {
		t.Errorf("unknown project status = %d, want 404", status)
	}
	if status, _ := get("/api/v1/git/compare", url.Values{"project": {id}, "base": {"main"}, "head": {"feature"}, "mode": {"sideways"}}); status != http.StatusBadRequest {
		t.Errorf("invalid mode status = %d, want 400", status)
	}
	if status, _ := get("/api/v1/git/compare", url.Values{
		"project": {id}, "base": {"main"}, "head": {"feature"}, "file": {"../escape"},
	}); status != http.StatusBadRequest {
		t.Errorf("invalid file status = %d, want 400", status)
	}
	if status, _ := get("/api/v1/git/graph", url.Values{"project": {""}}); status != http.StatusBadRequest {
		t.Errorf("missing project status = %d, want 400", status)
	}
	if status, _ := get("/api/v1/git/compare", url.Values{"project": {id}, "base": {"-x"}, "head": {"main"}}); status != http.StatusBadRequest {
		t.Errorf("option-like ref status = %d, want 400", status)
	}
	if status, _ := get("/api/v1/git/compare", url.Values{"project": {id}, "base": {"main"}}); status != http.StatusBadRequest {
		t.Errorf("missing head status = %d, want 400", status)
	}
	if status, _ := get("/api/v1/git/commit", url.Values{"project": {id}, "hash": {"deadbeef"}}); status != http.StatusBadRequest {
		t.Errorf("unknown hash status = %d, want 400", status)
	}
}

func TestGitWriteAPI(t *testing.T) {
	repo := testGitRepo(t)
	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)

	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	get := func(path string, query url.Values) (int, []byte) {
		t.Helper()
		response, err := testHTTPGet(t, server.URL+path+"?"+query.Encode())
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer response.Body.Close()
		var payload bytes.Buffer
		_, _ = payload.ReadFrom(response.Body)

		return response.StatusCode, payload.Bytes()
	}
	post := func(path string, body any) (int, gitflow.Operation) {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		response, err := testHTTPPost(t, server.URL+path, "application/json", bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer response.Body.Close()
		var result struct {
			Operation gitflow.Operation `json:"operation"`
		}
		_ = json.NewDecoder(response.Body).Decode(&result)

		return response.StatusCode, result.Operation
	}

	testWrite(t, filepath.Join(repo, "new.txt"), "new\n")
	status, body := get("/api/v1/git/changes", url.Values{"path": {repo}})
	if status != http.StatusOK {
		t.Fatalf("changes status = %d: %s", status, body)
	}
	var changes []gitflow.ChangeFile
	if err := json.Unmarshal(body, &changes); err != nil {
		t.Fatalf("decode changes: %v", err)
	}
	if len(changes) != 1 || changes[0].Path != "new.txt" || !changes[0].Untracked {
		t.Fatalf("changes = %+v", changes)
	}

	status, body = get("/api/v1/git/diff", url.Values{"path": {repo}, "file": {"new.txt"}})
	if status != http.StatusOK || !strings.Contains(string(body), "+new") {
		t.Fatalf("diff status = %d: %s", status, body)
	}

	status, operation := post("/api/v1/git/stage", gitFileRequest{Path: repo, Files: []string{"new.txt"}})
	if status != http.StatusAccepted {
		t.Fatalf("stage status = %d", status)
	}
	waitAPIoperation(t, a.operations, operation.ID)

	status, body = get("/api/v1/git/changes", url.Values{"path": {repo}})
	if status != http.StatusOK {
		t.Fatalf("changes after stage = %d: %s", status, body)
	}
	changes = nil
	if err := json.Unmarshal(body, &changes); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || !changes[0].Staged {
		t.Fatalf("changes after stage = %+v", changes)
	}

	status, body = get("/api/v1/git/safety", url.Values{"path": {repo}})
	if status != http.StatusOK {
		t.Fatalf("safety status = %d: %s", status, body)
	}
	var safety gitflow.Safety
	if err := json.Unmarshal(body, &safety); err != nil {
		t.Fatalf("decode safety: %v", err)
	}
	if !safety.GitignoreMissing {
		t.Errorf("safety = %+v, want a missing .gitignore", safety)
	}
	if len(safety.StagedBinary) != 0 {
		t.Errorf("safety = %+v, text file was reported as binary", safety)
	}

	status, operation = post("/api/v1/git/commit", gitCommitRequest{Path: repo, Message: "add new file"})
	if status != http.StatusAccepted {
		t.Fatalf("commit status = %d", status)
	}
	finished := waitAPIoperation(t, a.operations, operation.ID)
	if finished.Commit == "" {
		t.Errorf("commit operation = %+v", finished)
	}
	if subject := strings.TrimSpace(testGit(t, repo, "log", "-1", "--format=%s")); subject != "add new file" {
		t.Errorf("subject = %q", subject)
	}

	if status, _ := post("/api/v1/git/commit", gitCommitRequest{Path: repo, Message: " "}); status != http.StatusBadRequest {
		t.Errorf("empty message status = %d, want 400", status)
	}
	if status, _ := post("/api/v1/git/stage", gitFileRequest{Path: repo}); status != http.StatusBadRequest {
		t.Errorf("empty stage status = %d, want 400", status)
	}
	if status, _ := get("/api/v1/git/changes", url.Values{"path": {filepath.Join(repo, "missing")}}); status != http.StatusNotFound {
		t.Errorf("unknown worktree status = %d, want 404", status)
	}
	if status, _ := get("/api/v1/git/changes", url.Values{}); status != http.StatusBadRequest {
		t.Errorf("missing worktree status = %d, want 400", status)
	}
}

func TestGitChangesLinkedWorktree(t *testing.T) {
	repo := testGitRepo(t)
	linked := filepath.Join(filepath.Dir(repo), "linked")
	testGit(t, repo, "worktree", "add", "-b", "linked", linked)
	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)

	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees: []WorktreeStatus{
				{Path: repo, Branch: "main"},
				{Path: linked, Branch: "linked"},
			},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	testWrite(t, filepath.Join(linked, "linked.txt"), "linked\n")
	response, err := testHTTPGet(t, server.URL+"/api/v1/git/changes?"+url.Values{"path": {linked}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("changes status = %d", response.StatusCode)
	}
	var changes []gitflow.ChangeFile
	if err := json.NewDecoder(response.Body).Decode(&changes); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != "linked.txt" || !changes[0].Untracked {
		t.Fatalf("linked changes = %+v", changes)
	}

	payload, err := json.Marshal(gitFileRequest{Path: linked, Files: []string{"linked.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/stage", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("stage status = %d", response.StatusCode)
	}
	var result struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	waitAPIoperation(t, a.operations, result.Operation.ID)

	if staged := strings.TrimSpace(testGit(t, linked, "diff", "--cached", "--name-only")); staged != "linked.txt" {
		t.Errorf("staged in linked worktree = %q", staged)
	}
	if staged := strings.TrimSpace(testGit(t, repo, "diff", "--cached", "--name-only")); staged != "" {
		t.Errorf("main worktree index was touched: %q", staged)
	}
}

func TestGitWorktreeDeleteAPI(t *testing.T) {
	repo := testGitRepo(t)
	linked := filepath.Join(filepath.Dir(repo), "linked")
	testGit(t, repo, "worktree", "add", "-b", "linked", linked)
	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)

	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees: []WorktreeStatus{
				{Path: repo, Branch: "main"},
				{Path: linked, Branch: "linked"},
			},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	response, err := testHTTPGet(t, server.URL+"/api/v1/git/worktree/delete?"+url.Values{"path": {linked}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d", response.StatusCode)
	}
	var preview gitflow.WorktreeDeletion
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	if preview.Main || preview.Branch != "linked" {
		t.Fatalf("preview = %+v", preview)
	}

	testWrite(t, filepath.Join(linked, "scratch.txt"), "scratch\n")
	payload, err := json.Marshal(gitWorktreeDeleteRequest{Path: linked})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/worktree/delete", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("delete status = %d", response.StatusCode)
	}
	var started struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	if operation := waitAPIstate(t, a.operations, started.Operation.ID); operation.State != gitflow.OperationRejected {
		t.Fatalf("dirty deletion operation = %+v, want rejected", operation)
	}
	if _, err := os.Stat(linked); err != nil {
		t.Fatalf("worktree was removed without force: %v", err)
	}

	payload, err = json.Marshal(gitWorktreeDeleteRequest{Path: linked, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/worktree/delete", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("forced delete status = %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	if operation := waitAPIstate(t, a.operations, started.Operation.ID); operation.State != gitflow.OperationSucceeded {
		t.Fatalf("forced deletion operation = %+v", operation)
	}
	if _, err := os.Stat(linked); !os.IsNotExist(err) {
		t.Errorf("worktree still exists: %v", err)
	}
	if branch := strings.TrimSpace(testGit(t, repo, "branch", "--list", "linked")); branch != "" {
		t.Errorf("linked branch still exists: %q", branch)
	}
	if len(a.projectsSnapshot()) != 1 || len(a.projectsSnapshot()[0].Worktrees) != 1 {
		t.Errorf("projects = %+v, want the linked worktree removed", a.projectsSnapshot())
	}
}

func TestGitBranchDeleteAPI(t *testing.T) {
	repo := testGitRepo(t)
	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)

	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	testGit(t, repo, "branch", "merged-topic")
	response, err := testHTTPGet(t, server.URL+"/api/v1/git/branch/delete?"+url.Values{"project": {id}, "branch": {"merged-topic"}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d", response.StatusCode)
	}
	var preview gitflow.BranchDeletion
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Merged || preview.Commit == "" {
		t.Fatalf("preview = %+v", preview)
	}

	payload, err := json.Marshal(gitBranchDeleteRequest{Project: id, Branch: "merged-topic", Commit: preview.Commit})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/branch/delete", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("delete status = %d", response.StatusCode)
	}
	var started struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	if operation := waitAPIstate(t, a.operations, started.Operation.ID); operation.State != gitflow.OperationSucceeded {
		t.Fatalf("branch deletion operation = %+v", operation)
	}
	if branch := strings.TrimSpace(testGit(t, repo, "branch", "--list", "merged-topic")); branch != "" {
		t.Errorf("merged branch still exists: %q", branch)
	}

	// A checked-out branch is rejected before any ref is changed.
	payload, err = json.Marshal(gitBranchDeleteRequest{Project: id, Branch: "main", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/branch/delete", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("checked-out delete status = %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	if operation := waitAPIstate(t, a.operations, started.Operation.ID); operation.State != gitflow.OperationRejected {
		t.Fatalf("checked-out deletion operation = %+v, want rejected", operation)
	}
}

func TestGitPushAllAPI(t *testing.T) {
	repo := testGitRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	testGit(t, remote, "init", "--bare")
	testGit(t, repo, "remote", "add", "origin", remote)
	testGit(t, repo, "push", "-u", "origin", "main")
	testWrite(t, filepath.Join(repo, "ahead.txt"), "ahead\n")
	testGit(t, repo, "add", "-A")
	testGit(t, repo, "commit", "-m", "ahead of the remote")

	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)
	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	response, err := testHTTPGet(t, server.URL+"/api/v1/git/push-all?"+url.Values{"project": {id}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d", response.StatusCode)
	}
	var preview gitflow.PushAllPreview
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Worktrees) != 1 || !preview.Worktrees[0].Eligible || preview.Worktrees[0].Ahead != 1 {
		t.Fatalf("preview = %+v", preview)
	}

	payload, err := json.Marshal(gitPushAllRequest{Project: id, Paths: []string{repo}})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/push-all", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("push-all status = %d", response.StatusCode)
	}
	var started struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	if operation := waitAPIstate(t, a.operations, started.Operation.ID); operation.State != gitflow.OperationSucceeded {
		t.Fatalf("push-all operation = %+v", operation)
	}
	local := strings.TrimSpace(testGit(t, repo, "rev-parse", "main"))
	pushed := strings.TrimSpace(testGit(t, remote, "rev-parse", "main"))
	if local != pushed {
		t.Errorf("remote main = %s, want %s", pushed, local)
	}

	payload, err = json.Marshal(gitPushAllRequest{Project: id})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/push-all", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Errorf("empty push-all status = %d, want 400", response.StatusCode)
	}
}

func TestGitPartialPatchAPI(t *testing.T) {
	repo := testGitRepo(t)
	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)
	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	testWrite(t, filepath.Join(repo, "a.txt"), "base\none\ntwo\n")
	response, err := testHTTPGet(t, server.URL+"/api/v1/git/patch?"+url.Values{"path": {repo}, "file": {"a.txt"}, "staged": {"false"}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("patch status = %d", response.StatusCode)
	}
	var patch gitflow.FilePatch
	if err := json.NewDecoder(response.Body).Decode(&patch); err != nil {
		t.Fatal(err)
	}
	if patch.Fingerprint == "" || len(patch.Hunks) == 0 {
		t.Fatalf("patch = %+v", patch)
	}
	lineIndex := -1
	for _, hunk := range patch.Hunks {
		for _, line := range hunk.Lines {
			if line.Kind == "add" && line.Text == "two" {
				lineIndex = line.Index
			}
		}
	}
	if lineIndex < 0 {
		t.Fatalf("no 'two' addition in %+v", patch.Hunks)
	}

	payload, err := json.Marshal(gitPartialPatchRequest{
		Path:        repo,
		File:        "a.txt",
		Staged:      false,
		Fingerprint: patch.Fingerprint,
		Hunks:       []gitflow.HunkSelection{{Hunk: 0, Lines: []int{lineIndex}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/patch", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("apply status = %d", response.StatusCode)
	}
	var started struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	operation := waitAPIstate(t, a.operations, started.Operation.ID)
	if operation.State != gitflow.OperationSucceeded || operation.Kind != "partial-stage" {
		t.Fatalf("operation = %+v", operation)
	}
	if indexed := testGit(t, repo, "show", ":a.txt"); indexed != "base\ntwo\n" {
		t.Errorf("index content = %q", indexed)
	}

	response, err = testHTTPGet(t, server.URL+"/api/v1/git/patch?"+url.Values{"path": {repo}, "file": {"a.txt"}, "staged": {"maybe"}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid staged status = %d, want 400", response.StatusCode)
	}
}

func waitAPIstate(t *testing.T, manager *gitflow.Manager, id string) gitflow.Operation {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		operation, ok := manager.Operation(id)
		if ok {
			switch operation.State {
			case gitflow.OperationSucceeded, gitflow.OperationFailed, gitflow.OperationRejected,
				gitflow.OperationConflicted, gitflow.OperationCancelled:
				return operation
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s did not finish", id)

	return gitflow.Operation{}
}

func TestGitSquashAPI(t *testing.T) {
	repo := testGitRepo(t)
	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)
	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	response, err := testHTTPGet(t, server.URL+"/api/v1/git/squash?"+url.Values{"path": {repo}, "source": {"feature"}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d", response.StatusCode)
	}
	var preview gitflow.SquashPreview
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	if preview.Ahead != 1 || !preview.Clean || strings.TrimSpace(preview.SuggestedMessage) != "feature work" {
		t.Fatalf("preview = %+v", preview)
	}

	payload, err := json.Marshal(gitSquashRequest{
		Path:    repo,
		Source:  "feature",
		Message: "integrate feature work",
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/squash", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("squash status = %d", response.StatusCode)
	}
	var result struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	finished := waitAPIoperation(t, a.operations, result.Operation.ID)
	if finished.Commit == "" {
		t.Errorf("squash operation = %+v", finished)
	}
	if subject := strings.TrimSpace(testGit(t, repo, "log", "-1", "--format=%s")); subject != "integrate feature work" {
		t.Errorf("subject = %q", subject)
	}
	parents := strings.Fields(strings.TrimSpace(testGit(t, repo, "rev-list", "--parents", "-1", "HEAD")))
	if len(parents) != 2 {
		t.Errorf("parents = %v, want no merge commit", parents)
	}

	if response, err := testHTTPGet(t, server.URL+"/api/v1/git/squash?"+url.Values{"path": {repo}}.Encode()); err != nil {
		t.Fatal(err)
	} else {
		defer response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("missing source status = %d, want 400", response.StatusCode)
		}
	}
	if response, err := testHTTPGet(t, server.URL+"/api/v1/git/squash?"+url.Values{"path": {repo}, "source": {"missing"}}.Encode()); err != nil {
		t.Fatal(err)
	} else {
		defer response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("unknown source status = %d, want 400", response.StatusCode)
		}
	}
}

func TestGitMergeAPI(t *testing.T) {
	repo := testGitRepo(t)
	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)
	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	response, err := testHTTPGet(t, server.URL+"/api/v1/git/merge?"+url.Values{"path": {repo}, "source": {"feature"}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d", response.StatusCode)
	}
	var preview gitflow.SquashPreview
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	if !preview.CanFastForward {
		t.Errorf("preview = %+v, want canFastForward", preview)
	}

	payload, err := json.Marshal(gitMergeRequest{
		Path:    repo,
		Source:  "feature",
		Mode:    gitflow.MergeModeCommit,
		Message: "merge feature",
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/merge", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("merge status = %d", response.StatusCode)
	}
	var result struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	finished := waitAPIoperation(t, a.operations, result.Operation.ID)
	if finished.Commit == "" {
		t.Errorf("merge operation = %+v", finished)
	}
	parents := strings.Fields(strings.TrimSpace(testGit(t, repo, "rev-list", "--parents", "-1", "HEAD")))
	if len(parents) != 3 {
		t.Errorf("parents = %v, want a merge commit", parents)
	}
}

func TestGitCombineAPI(t *testing.T) {
	repo := testGitRepo(t)
	testGit(t, repo, "checkout", "feature")
	testWrite(t, filepath.Join(repo, "second.txt"), "second\n")
	testGit(t, repo, "add", "-A")
	testGit(t, repo, "commit", "-m", "second feature work")
	head := strings.TrimSpace(testGit(t, repo, "rev-parse", "HEAD"))
	previous := strings.TrimSpace(testGit(t, repo, "rev-parse", "HEAD~1"))

	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)
	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "feature"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	query := url.Values{"path": {repo}, "commit": {head, previous}}
	response, err := testHTTPGet(t, server.URL+"/api/v1/git/combine?"+query.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d", response.StatusCode)
	}
	var preview gitflow.CombinePreview
	if err := json.NewDecoder(response.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Commits) != 2 || !preview.Clean {
		t.Fatalf("preview = %+v", preview)
	}

	payload, err := json.Marshal(gitCombineRequest{
		Path:    repo,
		Commits: []string{head, previous},
		Message: "combine feature work",
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/combine", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("combine status = %d", response.StatusCode)
	}
	var result struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	finished := waitAPIoperation(t, a.operations, result.Operation.ID)
	if finished.Commit == "" {
		t.Errorf("combine operation = %+v", finished)
	}
	if subject := strings.TrimSpace(testGit(t, repo, "log", "-1", "--format=%s")); subject != "combine feature work" {
		t.Errorf("subject = %q", subject)
	}
	parents := strings.Fields(strings.TrimSpace(testGit(t, repo, "rev-list", "--parents", "-1", "HEAD")))
	if len(parents) != 2 {
		t.Errorf("parents = %v, want one parent", parents)
	}

	if response, err := testHTTPGet(t, server.URL+"/api/v1/git/combine?"+url.Values{"path": {repo}}.Encode()); err != nil {
		t.Fatal(err)
	} else {
		defer response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("missing commits status = %d, want 400", response.StatusCode)
		}
	}
}

func TestGitSyncAPI(t *testing.T) {
	repo := testGitRepo(t)
	remoteDir := t.TempDir()
	remote := filepath.Join(remoteDir, "remote.git")
	testGit(t, remoteDir, "init", "--bare", remote)
	testGit(t, repo, "remote", "add", "origin", remote)
	testGit(t, repo, "push", "-u", "origin", "main")

	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)
	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	post := func(path string, body any) gitflow.Operation {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		response, err := testHTTPPost(t, server.URL+path, "application/json", bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusAccepted {
			var failure struct {
				Error string `json:"error"`
			}
			_ = json.NewDecoder(response.Body).Decode(&failure)
			t.Fatalf("POST %s status = %d: %s", path, response.StatusCode, failure.Error)
		}
		var result struct {
			Operation gitflow.Operation `json:"operation"`
		}
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}

		return waitAPIoperation(t, a.operations, result.Operation.ID)
	}

	fetched := post("/api/v1/git/fetch", gitFetchRequest{Path: repo})
	if fetched.Kind != "fetch" || !strings.Contains(fetched.Output, "fetched 1 remote") {
		t.Errorf("fetch operation = %+v", fetched)
	}

	clone := filepath.Join(t.TempDir(), "clone")
	testGit(t, filepath.Dir(clone), "clone", "--branch", "main", remote, clone)
	testGit(t, clone, "config", "user.name", "Test")
	testGit(t, clone, "config", "user.email", "test@example.com")
	testGit(t, clone, "config", "commit.gpgsign", "false")
	testWrite(t, filepath.Join(clone, "remote.txt"), "remote\n")
	testGit(t, clone, "add", "-A")
	testGit(t, clone, "commit", "-m", "advance remote")
	testGit(t, clone, "push", "origin", "main")
	remoteHead := strings.TrimSpace(testGit(t, clone, "rev-parse", "HEAD"))

	pulled := post("/api/v1/git/pull", gitPullRequest{Path: repo, Strategy: "ff-only"})
	if pulled.Commit != remoteHead {
		t.Errorf("pull operation = %+v, want %s", pulled, remoteHead)
	}
	if head := strings.TrimSpace(testGit(t, repo, "rev-parse", "HEAD")); head != remoteHead {
		t.Errorf("HEAD = %s, want %s", head, remoteHead)
	}

	testWrite(t, filepath.Join(repo, "pushed.txt"), "pushed\n")
	testGit(t, repo, "add", "-A")
	testGit(t, repo, "commit", "-m", "advance local")
	localHead := strings.TrimSpace(testGit(t, repo, "rev-parse", "HEAD"))
	pushed := post("/api/v1/git/push", gitPushRequest{Path: repo})
	if pushed.Commit != localHead || pushed.Branch != "main" || pushed.Upstream != "origin/main" {
		t.Errorf("push operation = %+v", pushed)
	}
	if remoteHead = strings.TrimSpace(testGit(t, remote, "rev-parse", "main")); remoteHead != localHead {
		t.Errorf("remote HEAD = %s, want %s", remoteHead, localHead)
	}

	response, err := testHTTPPost(t, server.URL+"/api/v1/git/pull", "application/json",
		strings.NewReader(`{"path":"`+repo+`","strategy":"merge"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid strategy status = %d, want 400", response.StatusCode)
	}
}

func TestGitPullCreatesCheckpoint(t *testing.T) {
	repo := testGitRepo(t)
	remoteDir := t.TempDir()
	remote := filepath.Join(remoteDir, "remote.git")
	testGit(t, remoteDir, "init", "--bare", remote)
	testGit(t, repo, "remote", "add", "origin", remote)
	testGit(t, repo, "push", "-u", "origin", "main")

	clone := filepath.Join(t.TempDir(), "clone")
	testGit(t, filepath.Dir(clone), "clone", "--branch", "main", remote, clone)
	testGit(t, clone, "config", "user.name", "Test")
	testGit(t, clone, "config", "user.email", "test@example.com")
	testGit(t, clone, "config", "commit.gpgsign", "false")
	testWrite(t, filepath.Join(clone, "remote.txt"), "remote\n")
	testGit(t, clone, "add", "-A")
	testGit(t, clone, "commit", "-m", "advance remote")
	testGit(t, clone, "push", "origin", "main")

	ctx := t.Context()
	store := history.New(filepath.Join(t.TempDir(), "history"))
	historyRecorder, err := store.Ensure(ctx, repo)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)
	supervisor := recorder.New(recorder.Options{
		Interval: time.Hour,
		Workers:  1,
		Log:      discardAppLogger(),
	})
	supervisor.Set(repo, historyRecorder)
	a := &App{
		log:          discardAppLogger(),
		gitEngine:    gitflow.NewEngine(gitflow.Options{}),
		historyStore: store,
		supervisor:   supervisor,
		dirty:        newDirtyState(),
		gate:         snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	// Untracked files are allowed in a pull and give the checkpoint something
	// to record; a fully clean worktree has no new snapshot to take.
	testWrite(t, filepath.Join(repo, "scratch.txt"), "scratch\n")
	payload, err := json.Marshal(gitPullRequest{Path: repo, Strategy: "ff-only"})
	if err != nil {
		t.Fatal(err)
	}
	response, err := testHTTPPost(t, server.URL+"/api/v1/git/pull", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("pull status = %d", response.StatusCode)
	}
	var started struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	finished := waitAPIoperation(t, a.operations, started.Operation.ID)
	if finished.Checkpoint == "" {
		t.Fatalf("pull operation has no checkpoint: %+v", finished)
	}

	page, err := historyRecorder.Timeline(ctx, 20, 0, "")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	labeled := false
	for _, entry := range page.Entries {
		if entry.Hash == finished.Checkpoint && entry.Label == "pre-pull" {
			labeled = true
		}
	}
	if !labeled {
		t.Errorf("checkpoint %s is not labelled pre-pull: %+v", finished.Checkpoint, page.Entries)
	}

	// The checkpoint bypasses the supervisor's poll loop, but the project list
	// must still show it immediately, matching the timeline's newest entry.
	status, ok := supervisor.Status(repo)
	if !ok {
		t.Fatal("supervisor status missing for the worktree")
	}
	if status.LastHash != finished.Checkpoint || status.Snapshots != 1 {
		t.Errorf("supervisor status = %+v, want the checkpoint as the only snapshot", status)
	}
	if len(page.Entries) == 0 {
		t.Fatal("timeline is empty after checkpoint")
	}
	snapshotAt, err := time.Parse(time.RFC3339, status.LastSnapshot)
	if err != nil {
		t.Fatalf("parse supervisor last snapshot: %v", err)
	}
	latestAt, err := time.Parse(time.RFC3339, page.Entries[0].Time)
	if err != nil {
		t.Fatalf("parse timeline time: %v", err)
	}
	if diff := snapshotAt.Sub(latestAt); diff < -time.Second || diff > time.Second {
		t.Errorf("project list snapshot time %s differs from timeline %s by %s", status.LastSnapshot, page.Entries[0].Time, diff)
	}
}

func TestGitDeleteOrphanAPI(t *testing.T) {
	repo := testGitRepo(t)
	testWrite(t, filepath.Join(repo, "a.txt"), "stashed\n")
	testGit(t, repo, "stash", "push", "-q", "-m", "work in progress")

	commonDir := strings.TrimSpace(testGit(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	id := gitflow.ProjectID(commonDir)
	a := &App{
		log:       discardAppLogger(),
		gitEngine: gitflow.NewEngine(gitflow.Options{}),
		dirty:     newDirtyState(),
		gate:      snapshotgate.New(),
		projects: []ProjectStatus{{
			ID:           id,
			Name:         "project",
			CommonDir:    commonDir,
			MainWorktree: repo,
			Worktrees:    []WorktreeStatus{{Path: repo, Branch: "main"}},
		}},
	}
	a.operations = gitflow.NewManager(gitflow.ManagerOptions{Gate: a.gate})
	defer a.operations.Close()
	server := httptest.NewServer(a.handler())
	defer server.Close()

	response, err := testHTTPGet(t, server.URL+"/api/v1/git/graph?"+url.Values{"project": {id}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var graph gitflow.Graph
	if err := json.NewDecoder(response.Body).Decode(&graph); err != nil {
		t.Fatal(err)
	}
	var stashHash string
	for _, commit := range graph.Commits {
		if commit.Deletable && strings.Contains(commit.Subject, "work in progress") {
			stashHash = commit.Hash
		}
	}
	if stashHash == "" {
		t.Fatalf("no deletable stash commit in graph: %+v", graph.Commits)
	}

	payload, err := json.Marshal(gitDeleteCommitRequest{Path: repo, Hash: stashHash})
	if err != nil {
		t.Fatal(err)
	}
	response, err = testHTTPPost(t, server.URL+"/api/v1/git/commit/delete", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("delete status = %d", response.StatusCode)
	}
	var result struct {
		Operation gitflow.Operation `json:"operation"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	finished := waitAPIoperation(t, a.operations, result.Operation.ID)
	if !strings.Contains(finished.Output, "dropped stash@{0}") {
		t.Errorf("delete operation = %+v", finished)
	}
	removed := false
	for _, hash := range finished.Removed {
		if hash == stashHash {
			removed = true
		}
	}
	if !removed {
		t.Errorf("removed = %v, want %s", finished.Removed, stashHash)
	}
	if list := strings.TrimSpace(testGit(t, repo, "stash", "list")); list != "" {
		t.Errorf("stash list after delete = %q", list)
	}
}

func waitAPIoperation(t *testing.T, manager *gitflow.Manager, id string) gitflow.Operation {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		operation, ok := manager.Operation(id)
		if ok {
			switch operation.State {
			case gitflow.OperationSucceeded:
				return operation
			case gitflow.OperationFailed, gitflow.OperationRejected,
				gitflow.OperationConflicted, gitflow.OperationCancelled:
				t.Fatalf("operation = %+v", operation)
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s did not finish", id)

	return gitflow.Operation{}
}

func testGitRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	testGit(t, repo, "init", "-b", "main")
	testGit(t, repo, "config", "user.name", "Test")
	testGit(t, repo, "config", "user.email", "test@example.com")
	testGit(t, repo, "config", "commit.gpgsign", "false")
	testWrite(t, filepath.Join(repo, "a.txt"), "base\n")
	testGit(t, repo, "add", "-A")
	testGit(t, repo, "commit", "-m", "base")
	testGit(t, repo, "checkout", "-b", "feature")
	testWrite(t, filepath.Join(repo, "feature.txt"), "feature\n")
	testGit(t, repo, "add", "-A")
	testGit(t, repo, "commit", "-m", "feature work")
	testGit(t, repo, "checkout", "main")

	return repo
}
