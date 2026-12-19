package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/gitflow"
	"github.com/TheFranconianCoder/tachograph/internal/history"
	"github.com/TheFranconianCoder/tachograph/internal/version"
	"github.com/TheFranconianCoder/tachograph/internal/web"
)

// WorktreeRef is the compact worktree metadata the UI uses to resolve a
// timeline deep link, including for projects the Active only filter hides.
type WorktreeRef struct {
	ID        string `json:"id,omitempty"`
	Path      string `json:"path"`
	Project   string `json:"project"`
	Branch    string `json:"branch"`
	Snapshots int    `json:"snapshots,omitempty"`
}

// Status is the public, read-only view of the app.
type Status struct {
	Lifecycle        string              `json:"lifecycle"`
	Name             string              `json:"name"`
	Version          string              `json:"version"`
	UptimeSeconds    int64               `json:"uptimeSeconds"`
	Recording        bool                `json:"recording"`
	Paused           bool                `json:"paused"`
	WatcherEngine    string              `json:"watcherEngine"`
	DiffTool         string              `json:"diffTool"`
	WorktreeSetup    WorktreeSetupStatus `json:"worktreeSetup"`
	WorktreePatterns []string            `json:"worktreePatterns"`
	Autostart        bool                `json:"autostart"`
	ActiveOnly       bool                `json:"activeOnly"`
	Roots            []string            `json:"roots"`
	Git              GitConfig           `json:"git"`
	Projects         []ProjectStatus     `json:"projects"`
	// Worktrees covers every discovered worktree, including projects the Active
	// only filter hides from Projects, so a timeline deep link can still resolve
	// project, branch and worktree ID.
	Worktrees []WorktreeRef `json:"worktrees"`
	// Operations are the newest Git operations, oldest first. The Git drawer
	// watches them over SSE; a CLI commit waits on the same list.
	Operations []gitflow.Operation `json:"operations,omitempty"`
	Scanning   bool                `json:"scanning"`
	LastScan   string              `json:"lastScan,omitempty"`
	ScanError  string              `json:"scanError,omitempty"`
}

func (a *App) status() Status {
	a.mu.RLock()
	roots := make([]string, len(a.cfg.Roots))
	copy(roots, a.cfg.Roots)
	patterns := make([]string, len(a.cfg.Worktrees.Patterns))
	copy(patterns, a.cfg.Worktrees.Patterns)
	scanning := a.scanning
	lastScan := ""
	if !a.lastScan.IsZero() {
		lastScan = a.lastScan.Format(time.RFC3339)
	}
	scanError := a.scanError
	activeOnly := a.cfg.UI.ActiveOnly
	gitConfig := a.cfg.Git
	a.mu.RUnlock()

	recording := false
	paused := false
	if a.supervisor != nil {
		recording = a.supervisor.Recording()
		paused = a.supervisor.Paused()
	}
	diffTool := "git"
	if a.historyStore != nil && a.historyStore.Diff.Enabled() {
		diffTool = a.historyStore.Diff.Name
	}

	allProjects := a.projectsSnapshot()
	projects := allProjects
	if activeOnly {
		projects = filterActiveProjects(allProjects)
	}

	return Status{
		Lifecycle:        "ready",
		Name:             "Tachograph",
		Version:          version.String(),
		UptimeSeconds:    int64(time.Since(a.started).Seconds()),
		Recording:        recording,
		Paused:           paused,
		WatcherEngine:    a.watcherEngine,
		DiffTool:         diffTool,
		WorktreeSetup:    a.worktreeSetupStatus(),
		WorktreePatterns: patterns,
		Autostart:        a.autostartSnapshot(),
		ActiveOnly:       activeOnly,
		Roots:            roots,
		Git:              gitConfig,
		Projects:         projects,
		Worktrees:        worktreeRefs(allProjects),
		Operations:       a.operationsSnapshot(),
		Scanning:         scanning,
		LastScan:         lastScan,
		ScanError:        scanError,
	}
}

func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", a.handleHealth)
	mux.HandleFunc("GET /api/v1/status", a.handleStatus)
	mux.HandleFunc("POST /api/v1/quit", a.handleQuit)
	mux.HandleFunc("GET /api/v1/events", a.handleEvents)
	mux.HandleFunc("GET /api/v1/projects", a.handleProjects)
	mux.HandleFunc("PUT /api/v1/projects/active-only", a.handleActiveOnly)
	mux.HandleFunc("GET /api/v1/timeline", a.handleTimeline)
	mux.HandleFunc("GET /api/v1/snapshot", a.handleSnapshot)
	mux.HandleFunc("GET /api/v1/range", a.handleRange)
	mux.HandleFunc("GET /api/v1/worktree-diff", a.handleWorktreeDiff)
	mux.HandleFunc("GET /api/v1/git", a.handleGitInventory)
	mux.HandleFunc("GET /api/v1/git/graph", a.handleGitGraph)
	mux.HandleFunc("GET /api/v1/git/compare", a.handleGitCompare)
	mux.HandleFunc("GET /api/v1/git/commit", a.handleGitCommit)
	mux.HandleFunc("GET /api/v1/git/changes", a.handleGitChanges)
	mux.HandleFunc("GET /api/v1/git/safety", a.handleGitSafety)
	mux.HandleFunc("GET /api/v1/git/worktree/delete", a.handleGitWorktreeDeletionPreview)
	mux.HandleFunc("POST /api/v1/git/worktree/delete", a.handleGitWorktreeDelete)
	mux.HandleFunc("GET /api/v1/git/branch/delete", a.handleGitBranchDeletionPreview)
	mux.HandleFunc("POST /api/v1/git/branch/delete", a.handleGitBranchDelete)
	mux.HandleFunc("GET /api/v1/git/push-all", a.handleGitPushAllPreview)
	mux.HandleFunc("POST /api/v1/git/push-all", a.handleGitPushAll)
	mux.HandleFunc("GET /api/v1/git/diff", a.handleGitDiff)
	mux.HandleFunc("GET /api/v1/git/patch", a.handleGitFilePatch)
	mux.HandleFunc("POST /api/v1/git/patch", a.handleGitApplyFilePatch)
	mux.HandleFunc("POST /api/v1/git/stage", a.handleGitStage)
	mux.HandleFunc("POST /api/v1/git/unstage", a.handleGitUnstage)
	mux.HandleFunc("POST /api/v1/git/revert", a.handleGitRevert)
	mux.HandleFunc("GET /api/v1/git/ignore", a.handleGitIgnorePreview)
	mux.HandleFunc("POST /api/v1/git/ignore", a.handleGitIgnore)
	mux.HandleFunc("POST /api/v1/git/commit", a.handleGitCommitWrite)
	mux.HandleFunc("GET /api/v1/git/amend", a.handleGitAmendPreview)
	mux.HandleFunc("POST /api/v1/git/amend", a.handleGitAmend)
	mux.HandleFunc("GET /api/v1/git/merge", a.handleGitMergePreview)
	mux.HandleFunc("POST /api/v1/git/merge", a.handleGitMerge)
	mux.HandleFunc("POST /api/v1/git/merge/abort", a.handleGitMergeAbort)
	mux.HandleFunc("GET /api/v1/git/squash", a.handleGitSquashPreview)
	mux.HandleFunc("POST /api/v1/git/squash", a.handleGitSquash)
	mux.HandleFunc("POST /api/v1/git/squash/abort", a.handleGitSquashAbort)
	mux.HandleFunc("GET /api/v1/git/combine", a.handleGitCombinePreview)
	mux.HandleFunc("POST /api/v1/git/combine", a.handleGitCombine)
	mux.HandleFunc("POST /api/v1/git/commit/delete", a.handleGitDeleteCommit)
	mux.HandleFunc("POST /api/v1/git/tag", a.handleGitTag)
	mux.HandleFunc("POST /api/v1/git/tag/push", a.handleGitPushTag)
	mux.HandleFunc("POST /api/v1/git/tag/delete", a.handleGitDeleteTag)
	mux.HandleFunc("POST /api/v1/git/fetch", a.handleGitFetch)
	mux.HandleFunc("POST /api/v1/git/pull", a.handleGitPull)
	mux.HandleFunc("POST /api/v1/git/push", a.handleGitPush)
	mux.HandleFunc("POST /api/v1/git/operations/cancel", a.handleGitCancel)
	mux.HandleFunc("GET /api/v1/git/operations/output", a.handleGitOperationOutput)
	mux.HandleFunc("PUT /api/v1/snapshot/label", a.handleSetLabel)
	mux.HandleFunc("POST /api/v1/revert", a.handleRevert)
	mux.HandleFunc("GET /api/v1/roots", a.handleRootsList)
	mux.HandleFunc("POST /api/v1/roots", a.handleRootAdd)
	mux.HandleFunc("DELETE /api/v1/roots", a.handleRootRemove)
	mux.HandleFunc("GET /api/v1/patterns", a.handlePatternsList)
	mux.HandleFunc("POST /api/v1/patterns", a.handlePatternAdd)
	mux.HandleFunc("DELETE /api/v1/patterns", a.handlePatternRemove)
	mux.HandleFunc("POST /api/v1/scan", a.handleScan)
	mux.HandleFunc("GET /api/v1/lifecycle", a.handleWorktreeSetup)
	mux.HandleFunc("PUT /api/v1/lifecycle", a.handleWorktreeSetup)
	mux.HandleFunc("POST /api/v1/lifecycle/apply", a.handleApplyWorktreeSetup)
	mux.HandleFunc("PUT /api/v1/autostart", a.handleAutostart)
	mux.HandleFunc("POST /api/v1/recording/pause", a.handlePause)
	mux.HandleFunc("POST /api/v1/recording/resume", a.handleResume)
	mux.HandleFunc("POST /api/v1/recording/poll", a.handlePoll)
	mux.HandleFunc("POST /api/v1/worktrees/activate", a.handleActivateWorktree)
	mux.Handle("/", web.Handler())
	return guardRequests(mux)
}

func (a *App) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":    "ok",
		"lifecycle": "ready",
		"version":   version.String(),
	})
}

func (a *App) handleQuit(w http.ResponseWriter, _ *http.Request) {
	a.requestQuit()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "quitting"})
}

func (a *App) handleStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.status())
}

func (a *App) handleProjects(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.uiProjectsSnapshot())
}

type activeOnlyRequest struct {
	Enabled bool `json:"enabled"`
}

func (a *App) handleActiveOnly(w http.ResponseWriter, r *http.Request) {
	var request activeOnlyRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	a.mu.Lock()
	cfg := a.cfg
	cfg.UI.ActiveOnly = request.Enabled
	if err := SaveConfig(a.cfgPath, cfg); err != nil {
		a.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cfg = cfg
	a.mu.Unlock()

	// Enabling the filter can expose projects whose dirty or upstream state is
	// not known yet; wake the source check so the next payload is accurate.
	a.dirty.wakeUp()
	a.notifyStatus()
	writeJSON(w, http.StatusOK, map[string]bool{"activeOnly": request.Enabled})
}

func (a *App) handleRootsList(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"roots": a.rootsSnapshot()})
}

type rootRequest struct {
	Path string `json:"path"`
}

func (a *App) handleRootAdd(w http.ResponseWriter, r *http.Request) {
	var request rootRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	path, err := absoluteDirectory(request.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	a.mu.Lock()
	for _, root := range a.cfg.Roots {
		if root == path {
			a.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"roots": a.rootsSnapshot()})
			return
		}
	}
	cfg := a.cfg
	cfg.Roots = append(append([]string(nil), a.cfg.Roots...), path)
	if err := SaveConfig(a.cfgPath, cfg); err != nil {
		a.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cfg = cfg
	a.mu.Unlock()
	a.notifyStatus()

	go func() {
		if err := a.Scan(context.Background()); err != nil {
			a.log.Warn("scan after adding root failed", "err", err)
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{"roots": a.rootsSnapshot()})
}

func (a *App) handleRootRemove(w http.ResponseWriter, r *http.Request) {
	var request rootRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	path, err := filepath.Abs(strings.TrimSpace(request.Path))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	a.mu.Lock()
	roots := make([]string, 0, len(a.cfg.Roots))
	for _, root := range a.cfg.Roots {
		if root != path {
			roots = append(roots, root)
		}
	}
	cfg := a.cfg
	cfg.Roots = roots
	if err := SaveConfig(a.cfgPath, cfg); err != nil {
		a.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cfg = cfg
	a.mu.Unlock()
	a.notifyStatus()

	go func() {
		if err := a.Scan(context.Background()); err != nil {
			a.log.Warn("scan after removing root failed", "err", err)
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{"roots": a.rootsSnapshot()})
}

func (a *App) handleScan(w http.ResponseWriter, _ *http.Request) {
	go func() {
		if err := a.Scan(context.Background()); err != nil {
			a.log.Warn("manual scan failed", "err", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "scanning"})
}

func (a *App) handlePause(w http.ResponseWriter, _ *http.Request) {
	a.supervisor.Pause()
	a.notifyStatus()
	writeJSON(w, http.StatusOK, a.status())
}

func (a *App) handleResume(w http.ResponseWriter, _ *http.Request) {
	a.supervisor.Resume()
	a.notifyStatus()
	writeJSON(w, http.StatusOK, a.status())
}

func (a *App) handlePoll(w http.ResponseWriter, _ *http.Request) {
	go a.supervisor.Poll(context.Background())
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "polling"})
}

type activateWorktreeRequest struct {
	Path string `json:"path"`
}

func (a *App) handleActivateWorktree(w http.ResponseWriter, r *http.Request) {
	var request activateWorktreeRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	path := strings.TrimSpace(request.Path)
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	paths, ok := a.projectWorktreePaths(path)
	if !ok {
		writeError(w, http.StatusNotFound, "unknown worktree")
		return
	}
	if a.supervisor == nil {
		writeError(w, http.StatusServiceUnavailable, "recording is unavailable")
		return
	}
	if a.supervisor.Paused() {
		writeError(w, http.StatusConflict, "recording is paused")
		return
	}
	a.activateProject(path, paths)
	a.notifyStatus()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "activating"})
}

func (a *App) handleTimeline(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)
	file := strings.TrimSpace(r.URL.Query().Get("file"))
	if len(file) > 200 {
		writeError(w, http.StatusBadRequest, "file filter is too long")
		return
	}

	recorder, err := a.recorderForPath(r.Context(), path)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	page, err := recorder.Timeline(r.Context(), limit, offset, file)
	if err != nil {
		a.log.Warn("timeline failed", "path", path, "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the timeline")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *App) handleRange(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if path == "" || from == "" || to == "" {
		writeError(w, http.StatusBadRequest, "path, from and to are required")
		return
	}
	files, err := queryFiles(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	recorder, err := a.recorderForPath(r.Context(), path)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	ctx := history.WithDiffTheme(r.Context(), r.URL.Query().Get("theme"))
	detail, err := recorder.RangeDetail(ctx, from, to, files...)
	if errors.Is(err, history.ErrSnapshotNotFound) {
		writeError(w, http.StatusNotFound, "snapshot not found; it may have been compacted away")
		return
	}
	if errors.Is(err, history.ErrFileNotInSnapshot) {
		writeError(w, http.StatusNotFound, "file not found in this range")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (a *App) handleWorktreeDiff(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	files, err := queryFiles(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	recorder, err := a.recorderForPath(r.Context(), path)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	ctx := history.WithDiffTheme(r.Context(), r.URL.Query().Get("theme"))
	detail, err := recorder.WorktreeDetail(ctx, files...)
	if errors.Is(err, history.ErrFileNotInSnapshot) {
		writeError(w, http.StatusNotFound, "file not found in the worktree history")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (a *App) handleSetLabel(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Path  string `json:"path"`
		Hash  string `json:"hash"`
		Label string `json:"label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if strings.TrimSpace(request.Path) == "" || strings.TrimSpace(request.Hash) == "" {
		writeError(w, http.StatusBadRequest, "path and hash are required")
		return
	}

	recorder, err := a.recorderForPath(r.Context(), request.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	label, err := recorder.SetLabel(r.Context(), request.Hash, request.Label)
	if errors.Is(err, history.ErrSnapshotNotFound) {
		writeError(w, http.StatusNotFound, "snapshot not found; it may have been compacted away")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"label": label})
}

func (a *App) handleRevert(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Path  string   `json:"path"`
		From  string   `json:"from"`
		To    string   `json:"to"`
		Files []string `json:"files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if strings.TrimSpace(request.Path) == "" || strings.TrimSpace(request.From) == "" ||
		strings.TrimSpace(request.To) == "" {
		writeError(w, http.StatusBadRequest, "path, from and to are required")
		return
	}
	files, err := cleanRequestFiles(request.Files)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	recorder, err := a.recorderForPath(r.Context(), request.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	result, err := recorder.Revert(r.Context(), request.From, request.To, files...)
	if errors.Is(err, history.ErrSnapshotNotFound) {
		writeError(w, http.StatusNotFound, "snapshot not found; it may have been compacted away")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// The revert wrote into the worktree directly, so a live watcher saw
	// nothing and a hibernated one may be gone. Treat the change as ours:
	// wake the watcher and record the snapshot now instead of on the next
	// cold poll.
	if len(result.Restored) > 0 || len(result.Deleted) > 0 {
		a.activateWorktree(request.Path)
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *App) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	hash := strings.TrimSpace(r.URL.Query().Get("hash"))
	if path == "" || hash == "" {
		writeError(w, http.StatusBadRequest, "path and hash are required")
		return
	}
	files, err := queryFiles(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	recorder, err := a.recorderForPath(r.Context(), path)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	ctx := history.WithDiffTheme(r.Context(), r.URL.Query().Get("theme"))
	detail, err := recorder.SnapshotDetail(ctx, hash, files...)
	if errors.Is(err, history.ErrSnapshotNotFound) {
		writeError(w, http.StatusNotFound, "snapshot not found; it may have been compacted away")
		return
	}
	if errors.Is(err, history.ErrFileNotInSnapshot) {
		writeError(w, http.StatusNotFound, "file not found in this snapshot")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// recorderForPath resolves a real worktree path against the durable history
// registry. This also prevents the API from reading arbitrary Git repositories.
func (a *App) recorderForPath(ctx context.Context, path string) (*history.Recorder, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve worktree path: %w", err)
	}
	entries, err := a.historyStore.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("read history stores: %w", err)
	}
	for _, entry := range entries {
		if filepath.Clean(entry.Path) == filepath.Clean(absolute) {
			return a.historyStore.RecorderFromKnown(entry), nil
		}
	}
	return nil, fmt.Errorf("unknown worktree")
}

func queryInt(r *http.Request, name string, fallback int) int {
	value, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return fallback
	}
	return value
}

func worktreeRelativePath(value string) (string, bool) {
	cleaned := filepath.Clean(value)
	if cleaned == "." || cleaned == ".." || filepath.IsAbs(cleaned) {
		return "", false
	}
	if strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(cleaned), true
}

func queryFiles(r *http.Request) ([]string, error) {
	return cleanRequestFiles(r.URL.Query()["file"])
}

func cleanRequestFiles(values []string) ([]string, error) {
	files := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		cleaned, ok := worktreeRelativePath(value)
		if !ok {
			return nil, fmt.Errorf("file must be a relative path inside the worktree")
		}
		files = append(files, cleaned)
	}
	return files, nil
}

func absoluteDirectory(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("path %s: %w", absolute, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("path %s is not a directory", absolute)
	}
	return absolute, nil
}

// handleEvents is the live channel the UI will use when recording arrives. It
// already sends a heartbeat so the client-side connection code can be built and
// tested against a real stream.
func (a *App) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming is not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	sub := a.hub.Subscribe()
	defer a.hub.Unsubscribe(sub)
	a.dirty.wakeUp()

	// Every connection starts with a complete snapshot, so a reconnect needs no
	// replay and the client never depends on frames it missed. Subscribing first
	// means a change during the handshake is queued, not lost.
	if payload, err := a.statusEvent(); err == nil {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
			return
		}
		flusher.Flush()
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub.Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case payload := <-sub.Out():
			if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// Live state changes often; a browser cache must never serve an older
	// graph, inventory or status frame after a mutation.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
