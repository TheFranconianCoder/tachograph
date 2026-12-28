package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/TheFranconianCoder/tachograph/internal/diffview"
	"github.com/TheFranconianCoder/tachograph/internal/gitflow"
	"github.com/TheFranconianCoder/tachograph/internal/history"
)

var (
	errProjectRequired  = errors.New("project is required")
	errUnknownProject   = errors.New("unknown project")
	errNoCheckout       = errors.New("project has no checkout")
	errWorktreeRequired = errors.New("path is required")
	errUnknownWorktree  = errors.New("unknown worktree")
)

// projectByID resolves a project id against the discovered project registry.
// The id is stable over the common Git directory, so a deep link survives a
// restart even though the UI never embeds a path.
func (a *App) projectByID(id string) (ProjectStatus, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return ProjectStatus{}, errProjectRequired
	}
	for _, project := range a.projectsSnapshot() {
		if project.ID == id {
			return project, nil
		}
	}

	return ProjectStatus{}, fmt.Errorf("%w: %s", errUnknownProject, id)
}

// gitProjectPath returns the checkout a project-level read runs in. The main
// worktree is the reference checkout; a project without one cannot answer
// project-level reads.
func gitProjectPath(project ProjectStatus) (string, error) {
	if strings.TrimSpace(project.MainWorktree) != "" {
		return project.MainWorktree, nil
	}
	for _, worktree := range project.Worktrees {
		if strings.TrimSpace(worktree.Path) != "" {
			return worktree.Path, nil
		}
	}

	return "", errNoCheckout
}

func (a *App) gitProject(r *http.Request) (string, error) {
	project, err := a.projectByID(r.URL.Query().Get("project"))
	if err != nil {
		return "", err
	}
	path, err := gitProjectPath(project)
	if err != nil {
		return "", err
	}

	return path, nil
}

func (a *App) handleGitInventory(w http.ResponseWriter, r *http.Request) {
	path, err := a.gitProject(r)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	inventory, err := a.gitEngine.Inventory(r.Context(), path)
	if err != nil {
		a.log.Warn("git inventory failed", "path", path, "err", err)
		a.writeGitError(w, err)

		return
	}
	inventory.Operations = a.operationsSnapshot()
	writeJSON(w, http.StatusOK, inventory)
}

func (a *App) handleGitGraph(w http.ResponseWriter, r *http.Request) {
	path, err := a.gitProject(r)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	fallback := a.gitConfigSnapshot().GraphLimit
	graph, err := a.gitEngine.Graph(r.Context(), path, queryInt(r, "limit", fallback), queryInt(r, "skip", 0))
	if err != nil {
		a.log.Warn("git graph failed", "path", path, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, graph)
}

func (a *App) handleGitCompare(w http.ResponseWriter, r *http.Request) {
	path, err := a.gitProject(r)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	base := strings.TrimSpace(r.URL.Query().Get("base"))
	head := strings.TrimSpace(r.URL.Query().Get("head"))
	if base == "" || head == "" {
		writeError(w, http.StatusBadRequest, "base and head are required")

		return
	}
	file := strings.TrimSpace(r.URL.Query().Get("file"))
	ctx := diffview.WithTheme(r.Context(), r.URL.Query().Get("theme"))
	compare, err := a.gitEngine.Compare(ctx, path, base, head, r.URL.Query().Get("mode"), file)
	if err != nil {
		a.log.Warn("git compare failed", "path", path, "base", base, "head", head, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, compare)
}

func (a *App) handleGitCommit(w http.ResponseWriter, r *http.Request) {
	path, err := a.gitProject(r)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	hash := strings.TrimSpace(r.URL.Query().Get("hash"))
	if hash == "" {
		writeError(w, http.StatusBadRequest, "hash is required")

		return
	}
	files, err := queryFiles(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())

		return
	}
	ctx := diffview.WithTheme(r.Context(), r.URL.Query().Get("theme"))
	detail, err := a.gitEngine.CommitDetail(ctx, path, hash, files)
	if err != nil {
		a.log.Warn("git commit detail failed", "path", path, "hash", hash, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (a *App) handleGitChanges(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	changes, err := a.gitEngine.Changes(r.Context(), worktree.Path)
	if err != nil {
		a.log.Warn("git changes failed", "path", worktree.Path, "err", err)
		a.writeGitError(w, err)

		return
	}
	if changes == nil {
		changes = []gitflow.ChangeFile{}
	}
	writeJSON(w, http.StatusOK, changes)
}

func (a *App) handleGitSafety(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	safety, err := a.gitEngine.Safety(r.Context(), worktree.Path)
	if err != nil {
		a.log.Warn("git safety failed", "path", worktree.Path, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, safety)
}

func (a *App) handleGitWorktreeDeletionPreview(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	preview, err := a.gitEngine.WorktreeDeletion(r.Context(), worktree.Path)
	if err != nil {
		a.log.Warn("git worktree deletion preview failed", "path", worktree.Path, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) handleGitWorktreeDelete(w http.ResponseWriter, r *http.Request) {
	var request gitWorktreeDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	path := worktree.Path
	force := request.Force
	a.submitGitOperation(w, project, path, "worktree-delete", worktree.Branch, true, func(ctx context.Context) (gitflow.Result, error) {
		result, err := a.gitEngine.DeleteWorktree(ctx, path, force)
		if err != nil {
			return result, err
		}
		if err := a.cleanupDeletedWorktree(ctx, path); err != nil {
			result.Output = strings.TrimSpace(result.Output + "\n" + err.Error())
		}

		return result, nil
	})
}

func (a *App) handleGitBranchDeletionPreview(w http.ResponseWriter, r *http.Request) {
	path, err := a.gitProject(r)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	branch := r.URL.Query().Get("branch")
	preview, err := a.gitEngine.BranchDeletion(r.Context(), path, branch)
	if err != nil {
		a.log.Warn("git branch deletion preview failed", "path", path, "branch", branch, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) handleGitBranchDelete(w http.ResponseWriter, r *http.Request) {
	var request gitBranchDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	project, err := a.projectByID(request.Project)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	path, err := gitProjectPath(project)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	branch := strings.TrimSpace(request.Branch)
	commit := strings.TrimSpace(request.Commit)
	force := request.Force
	a.submitGitOperation(w, project, project.MainWorktree, "branch-delete", branch, false, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.DeleteBranch(ctx, path, branch, force, commit)
	})
}

func (a *App) handleGitPushAllPreview(w http.ResponseWriter, r *http.Request) {
	path, err := a.gitProject(r)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	preview, err := a.gitEngine.PushAllPreview(r.Context(), path)
	if err != nil {
		a.log.Warn("git push-all preview failed", "path", path, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) handleGitPushAll(w http.ResponseWriter, r *http.Request) {
	var request gitPushAllRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	if len(request.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "select at least one worktree")

		return
	}
	project, err := a.projectByID(request.Project)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	path, err := gitProjectPath(project)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	worktree := project.MainWorktree
	if worktree == "" {
		worktree = path
	}
	paths := append([]string(nil), request.Paths...)
	a.submitGitOperation(w, project, worktree, "push-all", fmt.Sprintf("%d worktrees", len(paths)), false, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.PushAll(ctx, path, paths)
	})
}

func (a *App) handleGitFilePatch(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	staged := false
	if value := strings.TrimSpace(r.URL.Query().Get("staged")); value != "" {
		staged, err = strconv.ParseBool(value)
		if err != nil {
			writeError(w, http.StatusBadRequest, "staged must be true or false")

			return
		}
	}
	patch, err := a.gitEngine.FilePatch(r.Context(), worktree.Path, r.URL.Query().Get("file"), staged)
	if err != nil {
		a.log.Warn("git file patch failed", "path", worktree.Path, "file", r.URL.Query().Get("file"), "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, patch)
}

func (a *App) handleGitApplyFilePatch(w http.ResponseWriter, r *http.Request) {
	var request gitPartialPatchRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	kind := "partial-stage"
	if request.Staged {
		kind = "partial-unstage"
	}
	file := request.File
	fingerprint := request.Fingerprint
	selection := request.Hunks
	staged := request.Staged
	a.submitGitOperation(w, project, worktree.Path, kind, file, true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.ApplyFilePatch(ctx, worktree.Path, file, staged, fingerprint, selection)
	})
}

func (a *App) handleGitDiff(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	files, err := queryFiles(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())

		return
	}
	file := ""
	if len(files) > 0 {
		file = files[0]
	}
	staged := false
	if value := strings.TrimSpace(r.URL.Query().Get("staged")); value != "" {
		staged, err = strconv.ParseBool(value)
		if err != nil {
			writeError(w, http.StatusBadRequest, "staged must be true or false")

			return
		}
	}
	ctx := diffview.WithTheme(r.Context(), r.URL.Query().Get("theme"))
	diff, err := a.gitEngine.Diff(ctx, worktree.Path, file, staged)
	if err != nil {
		a.log.Warn("git diff failed", "path", worktree.Path, "file", file, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, diff)
}

type gitFileRequest struct {
	Path  string   `json:"path"`
	Files []string `json:"files"`
	All   bool     `json:"all"`
}

type gitRevertRequest struct {
	Path    string `json:"path"`
	File    string `json:"file"`
	OldPath string `json:"oldPath,omitempty"`
	Staged  bool   `json:"staged"`
}

type gitIgnoreRequest struct {
	Path    string `json:"path"`
	File    string `json:"file"`
	Pattern string `json:"pattern"`
}

type gitCommitRequest struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type gitSquashRequest struct {
	Path           string `json:"path"`
	Source         string `json:"source"`
	Message        string `json:"message"`
	AllowUnrelated bool   `json:"allowUnrelated"`
}

type gitSquashAbortRequest struct {
	Path string `json:"path"`
}

type gitCombineRequest struct {
	Path           string   `json:"path"`
	Commits        []string `json:"commits"`
	Message        string   `json:"message"`
	AllowPublished bool     `json:"allowPublished"`
}

type gitFetchRequest struct {
	Path  string `json:"path"`
	Prune *bool  `json:"prune"`
}

type gitPullRequest struct {
	Path     string `json:"path"`
	Strategy string `json:"strategy"`
}

type gitPushRequest struct {
	Path    string `json:"path"`
	Publish bool   `json:"publish"`
	Remote  string `json:"remote"`
}

type gitCancelRequest struct {
	ID string `json:"id"`
}

type gitDeleteCommitRequest struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

type gitAmendRequest struct {
	Path           string `json:"path"`
	Message        string `json:"message"`
	AllowPublished bool   `json:"allowPublished"`
	Sign           bool   `json:"sign"`
	ExpectedHead   string `json:"expectedHead"`
}

type gitMergeRequest struct {
	Path           string `json:"path"`
	Source         string `json:"source"`
	Mode           string `json:"mode"`
	Message        string `json:"message"`
	AllowUnrelated bool   `json:"allowUnrelated"`
}

type gitTagRequest struct {
	Path      string `json:"path"`
	Ref       string `json:"ref"`
	Name      string `json:"name"`
	Message   string `json:"message"`
	Annotated bool   `json:"annotated"`
	Push      bool   `json:"push"`
	Remote    string `json:"remote"`
}

type gitTagNameRequest struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Remote string `json:"remote"`
}

type gitWorktreeDeleteRequest struct {
	Path  string `json:"path"`
	Force bool   `json:"force"`
}

type gitBranchDeleteRequest struct {
	Project string `json:"project"`
	Branch  string `json:"branch"`
	Commit  string `json:"commit"`
	Force   bool   `json:"force"`
}

type gitPushAllRequest struct {
	Project string   `json:"project"`
	Paths   []string `json:"paths"`
}

type gitPartialPatchRequest struct {
	Path        string                  `json:"path"`
	File        string                  `json:"file"`
	Staged      bool                    `json:"staged"`
	Fingerprint string                  `json:"fingerprint"`
	Hunks       []gitflow.HunkSelection `json:"hunks"`
}

func (a *App) handleGitStage(w http.ResponseWriter, r *http.Request) {
	var request gitFileRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	files, err := cleanRequestFiles(request.Files)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())

		return
	}
	if !request.All && len(files) == 0 {
		writeError(w, http.StatusBadRequest, "files or all is required")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	a.submitGitOperation(w, project, worktree.Path, "stage", "", true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Stage(ctx, worktree.Path, files, request.All)
	})
}

func (a *App) handleGitUnstage(w http.ResponseWriter, r *http.Request) {
	var request gitFileRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	files, err := cleanRequestFiles(request.Files)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())

		return
	}
	if !request.All && len(files) == 0 {
		writeError(w, http.StatusBadRequest, "files or all is required")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	a.submitGitOperation(w, project, worktree.Path, "unstage", "", true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Unstage(ctx, worktree.Path, files, request.All)
	})
}

func (a *App) handleGitRevert(w http.ResponseWriter, r *http.Request) {
	var request gitRevertRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	file := strings.TrimSpace(request.File)
	if file == "" {
		writeError(w, http.StatusBadRequest, "file is required")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	oldPath := request.OldPath
	staged := request.Staged
	a.submitGitOperation(w, project, worktree.Path, "revert", file, true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Revert(ctx, worktree.Path, file, oldPath, staged)
	})
}

func (a *App) handleGitIgnorePreview(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	file := strings.TrimSpace(r.URL.Query().Get("file"))
	if file == "" {
		writeError(w, http.StatusBadRequest, "file is required")

		return
	}
	preview, err := a.gitEngine.IgnorePreview(r.Context(), worktree.Path, file)
	if err != nil {
		a.log.Warn("git ignore preview failed", "path", worktree.Path, "file", file, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) handleGitIgnore(w http.ResponseWriter, r *http.Request) {
	var request gitIgnoreRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	file := strings.TrimSpace(request.File)
	if file == "" {
		writeError(w, http.StatusBadRequest, "file is required")

		return
	}
	pattern := strings.TrimSpace(request.Pattern)
	if pattern == "" {
		writeError(w, http.StatusBadRequest, "pattern is required")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	a.submitGitOperation(w, project, worktree.Path, "ignore", file, true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Ignore(ctx, worktree.Path, file, pattern)
	})
}

func (a *App) handleGitCommitWrite(w http.ResponseWriter, r *http.Request) {
	var request gitCommitRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	if strings.TrimSpace(request.Message) == "" {
		writeError(w, http.StatusBadRequest, gitflow.ErrEmptyMessage.Error())

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	message := request.Message
	a.submitGitOperation(w, project, worktree.Path, "commit", message, true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Commit(ctx, worktree.Path, message)
	})
}

func (a *App) handleGitAmendPreview(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	preview, err := a.gitEngine.AmendPreview(r.Context(), worktree.Path)
	if err != nil {
		a.log.Warn("git amend preview failed", "path", worktree.Path, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) handleGitAmend(w http.ResponseWriter, r *http.Request) {
	var request gitAmendRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	if strings.TrimSpace(request.Message) == "" {
		writeError(w, http.StatusBadRequest, gitflow.ErrEmptyMessage.Error())

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	message := request.Message
	allowPublished := request.AllowPublished
	sign := request.Sign
	expectedHead := strings.TrimSpace(request.ExpectedHead)
	a.submitGitOperation(w, project, worktree.Path, "amend", message, true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Amend(ctx, gitflow.AmendOptions{
			Path:           worktree.Path,
			Message:        message,
			AllowPublished: allowPublished,
			Sign:           sign,
			ExpectedHead:   expectedHead,
		})
	})
}

func (a *App) handleGitMergePreview(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	if source == "" {
		writeError(w, http.StatusBadRequest, "source is required")

		return
	}
	preview, err := a.gitEngine.SquashPreview(r.Context(), worktree.Path, source)
	if err != nil {
		a.log.Warn("git merge preview failed", "path", worktree.Path, "source", source, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) handleGitMerge(w http.ResponseWriter, r *http.Request) {
	var request gitMergeRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	if strings.TrimSpace(request.Source) == "" {
		writeError(w, http.StatusBadRequest, "source is required")

		return
	}
	mode := strings.ToLower(strings.TrimSpace(request.Mode))
	if mode == "" {
		mode = gitflow.MergeModeSquash
	}
	switch mode {
	case gitflow.MergeModeSquash, gitflow.MergeModeCommit, gitflow.MergeModeFastForward:
	default:
		writeError(w, http.StatusBadRequest, "mode must be squash, merge or ff-only")

		return
	}
	if mode != gitflow.MergeModeFastForward && strings.TrimSpace(request.Message) == "" {
		writeError(w, http.StatusBadRequest, gitflow.ErrEmptyMessage.Error())

		return
	}
	if request.AllowUnrelated && !a.gitConfigSnapshot().AllowUnrelatedHistories {
		writeError(w, http.StatusBadRequest, "unrelated histories are disabled in git.allowUnrelatedHistories")

		return
	}
	project, target, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	source := strings.TrimSpace(request.Source)
	message := request.Message
	allowUnrelated := request.AllowUnrelated
	kind := "merge"
	label := "pre-merge " + source
	if mode == gitflow.MergeModeSquash {
		kind = "squash"
		label = "pre-squash " + source
	}
	a.submitGitOperation(w, project, target.Path, kind, message, true, func(ctx context.Context) (gitflow.Result, error) {
		checkpoint, err := a.checkpointWorktree(ctx, target.Path, label)
		if err != nil {
			return gitflow.Result{}, err
		}
		result, err := a.gitEngine.Merge(ctx, gitflow.MergeOptions{
			Target:         target.Path,
			Source:         source,
			Mode:           mode,
			Message:        message,
			AllowUnrelated: allowUnrelated,
		})
		result.Checkpoint = checkpoint

		return result, err
	})
}

func (a *App) handleGitMergeAbort(w http.ResponseWriter, r *http.Request) {
	var request gitSquashAbortRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	project, target, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	a.submitGitOperation(w, project, target.Path, "merge-abort", "", true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.AbortMerge(ctx, target.Path)
	})
}

func (a *App) handleGitSquashPreview(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	if source == "" {
		writeError(w, http.StatusBadRequest, "source is required")

		return
	}
	preview, err := a.gitEngine.SquashPreview(r.Context(), worktree.Path, source)
	if err != nil {
		a.log.Warn("git squash preview failed", "path", worktree.Path, "source", source, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) handleGitSquash(w http.ResponseWriter, r *http.Request) {
	var request gitSquashRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	if strings.TrimSpace(request.Source) == "" {
		writeError(w, http.StatusBadRequest, "source is required")

		return
	}
	if strings.TrimSpace(request.Message) == "" {
		writeError(w, http.StatusBadRequest, gitflow.ErrEmptyMessage.Error())

		return
	}
	allowUnrelated := request.AllowUnrelated
	if allowUnrelated && !a.gitConfigSnapshot().AllowUnrelatedHistories {
		writeError(w, http.StatusBadRequest, "unrelated histories are disabled in git.allowUnrelatedHistories")

		return
	}
	project, target, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	source := strings.TrimSpace(request.Source)
	message := request.Message
	a.submitGitOperation(w, project, target.Path, "squash", message, true, func(ctx context.Context) (gitflow.Result, error) {
		checkpoint, err := a.checkpointWorktree(ctx, target.Path, "pre-squash "+source)
		if err != nil {
			return gitflow.Result{}, err
		}
		result, err := a.gitEngine.Squash(ctx, gitflow.SquashOptions{
			Target:         target.Path,
			Source:         source,
			Message:        message,
			AllowUnrelated: allowUnrelated,
		})
		result.Checkpoint = checkpoint

		return result, err
	})
}

func (a *App) handleGitSquashAbort(w http.ResponseWriter, r *http.Request) {
	var request gitSquashAbortRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	project, target, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	a.submitGitOperation(w, project, target.Path, "squash-abort", "", true, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.AbortSquash(ctx, target.Path)
	})
}

func (a *App) handleGitCombinePreview(w http.ResponseWriter, r *http.Request) {
	_, worktree, err := a.worktreeByPath(r.URL.Query().Get("path"))
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	commits := r.URL.Query()["commit"]
	if len(commits) < 2 {
		writeError(w, http.StatusBadRequest, gitflow.ErrTooFewCommits.Error())

		return
	}
	preview, err := a.gitEngine.CombinePreview(r.Context(), worktree.Path, commits)
	if err != nil {
		a.log.Warn("git combine preview failed", "path", worktree.Path, "err", err)
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (a *App) handleGitCombine(w http.ResponseWriter, r *http.Request) {
	var request gitCombineRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	if len(request.Commits) < 2 {
		writeError(w, http.StatusBadRequest, gitflow.ErrTooFewCommits.Error())

		return
	}
	if strings.TrimSpace(request.Message) == "" {
		writeError(w, http.StatusBadRequest, gitflow.ErrEmptyMessage.Error())

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	commits := append([]string(nil), request.Commits...)
	message := request.Message
	allowPublished := request.AllowPublished
	a.submitGitOperation(w, project, worktree.Path, "combine", message, true, func(ctx context.Context) (gitflow.Result, error) {
		checkpoint, err := a.checkpointWorktree(ctx, worktree.Path, "pre-combine")
		if err != nil {
			return gitflow.Result{}, err
		}
		result, err := a.gitEngine.Combine(ctx, gitflow.CombineOptions{
			Path:           worktree.Path,
			Commits:        commits,
			Message:        message,
			AllowPublished: allowPublished,
		})
		result.Checkpoint = checkpoint

		return result, err
	})
}

func (a *App) handleGitDeleteCommit(w http.ResponseWriter, r *http.Request) {
	var request gitDeleteCommitRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	hash := strings.TrimSpace(request.Hash)
	if hash == "" {
		writeError(w, http.StatusBadRequest, "hash is required")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	a.submitGitOperation(w, project, worktree.Path, "commit-delete", "", false, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.DeleteOrphanCommit(ctx, worktree.Path, hash)
	})
}

func (a *App) handleGitTag(w http.ResponseWriter, r *http.Request) {
	var request gitTagRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "tag name is required")

		return
	}
	if request.Annotated && strings.TrimSpace(request.Message) == "" {
		writeError(w, http.StatusBadRequest, gitflow.ErrEmptyMessage.Error())

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	ref := strings.TrimSpace(request.Ref)
	message := request.Message
	annotated := request.Annotated
	push := request.Push
	remote := strings.TrimSpace(request.Remote)
	a.submitGitOperation(w, project, worktree.Path, "tag", name, false, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Tag(ctx, gitflow.TagOptions{
			Path:      worktree.Path,
			Ref:       ref,
			Name:      name,
			Message:   message,
			Annotated: annotated,
			Push:      push,
			Remote:    remote,
		})
	})
}

func (a *App) handleGitPushTag(w http.ResponseWriter, r *http.Request) {
	var request gitTagNameRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "tag name is required")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	remote := strings.TrimSpace(request.Remote)
	a.submitGitOperation(w, project, worktree.Path, "tag-push", name, false, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.PushTag(ctx, worktree.Path, name, remote)
	})
}

func (a *App) handleGitDeleteTag(w http.ResponseWriter, r *http.Request) {
	var request gitTagNameRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "tag name is required")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	remote := strings.TrimSpace(request.Remote)
	a.submitGitOperation(w, project, worktree.Path, "tag-delete", name, false, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.DeleteTag(ctx, worktree.Path, name, remote)
	})
}

func (a *App) handleGitFetch(w http.ResponseWriter, r *http.Request) {
	var request gitFetchRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	prune := a.gitConfigSnapshot().FetchPrune
	if request.Prune != nil {
		prune = *request.Prune
	}
	a.submitGitOperation(w, project, worktree.Path, "fetch", "", false, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Fetch(ctx, worktree.Path, prune)
	})
}

func (a *App) handleGitPull(w http.ResponseWriter, r *http.Request) {
	var request gitPullRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	strategy := strings.ToLower(strings.TrimSpace(request.Strategy))
	if strategy == "" {
		strategy = a.gitConfigSnapshot().Pull
	}
	if strategy != "ff-only" {
		writeError(w, http.StatusBadRequest, "only the ff-only pull strategy is supported")

		return
	}
	a.submitGitOperation(w, project, worktree.Path, "pull", "", true, func(ctx context.Context) (gitflow.Result, error) {
		checkpoint, err := a.checkpointWorktree(ctx, worktree.Path, "pre-pull")
		if err != nil {
			return gitflow.Result{}, err
		}
		result, err := a.gitEngine.Pull(ctx, worktree.Path, strategy)
		result.Checkpoint = checkpoint

		return result, err
	})
}

func (a *App) handleGitPush(w http.ResponseWriter, r *http.Request) {
	var request gitPushRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	project, worktree, err := a.worktreeByPath(request.Path)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	publish := request.Publish
	remote := strings.TrimSpace(request.Remote)
	a.submitGitOperation(w, project, worktree.Path, "push", "", false, func(ctx context.Context) (gitflow.Result, error) {
		return a.gitEngine.Push(ctx, worktree.Path, publish, remote)
	})
}

func (a *App) handleGitCancel(w http.ResponseWriter, r *http.Request) {
	var request gitCancelRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	if a.operations == nil {
		writeError(w, http.StatusInternalServerError, "the Git operation manager is not configured")

		return
	}
	if err := a.operations.Cancel(strings.TrimSpace(request.ID)); err != nil {
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"cancelled": true})
}

func (a *App) handleGitOperationOutput(w http.ResponseWriter, r *http.Request) {
	if a.operations == nil {
		writeError(w, http.StatusInternalServerError, "the Git operation manager is not configured")

		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "id is required")

		return
	}
	detail, ok := a.operations.DetailOutput(id)
	if !ok {
		writeError(w, http.StatusNotFound, gitflow.ErrUnknownOperation.Error())

		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// checkpointWorktree records the target before a pull, squash, combine or
// abort and labels the snapshot. A clean target has nothing new to snapshot, so
// an empty checkpoint is fine; any other snapshot error aborts before Git
// mutates the worktree.
func (a *App) checkpointWorktree(ctx context.Context, worktree, label string) (string, error) {
	if a.historyStore == nil {
		return "", nil
	}
	recorder, err := a.historyStore.Ensure(ctx, worktree)
	if err != nil {
		return "", fmt.Errorf("prepare checkpoint: %w", err)
	}
	snapshot, err := recorder.Snapshot(ctx)
	if errors.Is(err, history.ErrNoChanges) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("create checkpoint: %w", err)
	}
	if _, err := recorder.SetLabel(ctx, snapshot.Hash, label); err != nil {
		a.log.Warn("could not label the checkpoint", "path", worktree, "hash", snapshot.Hash, "err", err)
	}
	if a.supervisor != nil {
		a.supervisor.RecordSnapshot(recorder.Worktree.Path, snapshot)
	}

	return snapshot.Hash, nil
}

func (a *App) submitGitOperation(w http.ResponseWriter, project ProjectStatus, worktree, kind, message string, gated bool, run func(context.Context) (gitflow.Result, error)) {
	if a.operations == nil {
		writeError(w, http.StatusInternalServerError, "the Git operation manager is not configured")

		return
	}
	operation, err := a.operations.Submit(project.ID, kind, worktree, message, gated, run)
	if err != nil {
		a.writeGitError(w, err)

		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"operation": operation})
}

func (a *App) operationsSnapshot() []gitflow.Operation {
	if a.operations == nil {
		return []gitflow.Operation{}
	}

	return a.operations.Snapshot()
}

// gitConfigSnapshot returns the Git settings of the running configuration
// without exposing the mutable Config.
func (a *App) gitConfigSnapshot() GitConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return a.cfg.Git
}

// worktreeByPath resolves a worktree-scoped request against the discovered
// worktrees. The API never passes arbitrary paths to Git.
func (a *App) worktreeByPath(raw string) (ProjectStatus, WorktreeStatus, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ProjectStatus{}, WorktreeStatus{}, errWorktreeRequired
	}
	absolute, err := filepath.Abs(raw)
	if err != nil {
		return ProjectStatus{}, WorktreeStatus{}, fmt.Errorf("%w: %s", errUnknownWorktree, raw)
	}
	target := filepath.Clean(absolute)
	for _, project := range a.projectsSnapshot() {
		for _, worktree := range project.Worktrees {
			if filepath.Clean(worktree.Path) == target {
				return project, worktree, nil
			}
		}
	}

	return ProjectStatus{}, WorktreeStatus{}, fmt.Errorf("%w: %s", errUnknownWorktree, raw)
}

// cleanupDeletedWorktree removes the app-side records of a worktree that Git
// has already removed: supervisor entry, activity, the history placeholder and
// snapshot branch, and the discovery entry. Remote branches are untouched.
func (a *App) cleanupDeletedWorktree(ctx context.Context, path string) error {
	if a.supervisor != nil {
		a.supervisor.Remove(path)
	}
	if a.dirty != nil {
		a.forgetWorktree(path)
	}

	var problems []string
	if a.historyStore != nil {
		known, err := a.historyStore.List(ctx)
		if err != nil {
			problems = append(problems, fmt.Sprintf("list history: %v", err))
		} else {
			target := filepath.Clean(path)
			for _, entry := range known {
				if filepath.Clean(entry.Path) != target {
					continue
				}
				if err := a.historyStore.RemoveWorktree(ctx, entry); err != nil {
					problems = append(problems, fmt.Sprintf("remove history: %v", err))
				}

				break
			}
		}
	}

	target := filepath.Clean(path)
	a.mu.Lock()
	for index := range a.projects {
		kept := a.projects[index].Worktrees[:0]
		for _, worktree := range a.projects[index].Worktrees {
			if filepath.Clean(worktree.Path) != target {
				kept = append(kept, worktree)
			}
		}
		a.projects[index].Worktrees = kept
	}
	a.mu.Unlock()
	a.notifyStatus()

	if a.supervisor != nil && a.historyStore != nil {
		go func() {
			if err := a.Scan(context.Background()); err != nil {
				a.log.Warn("scan after worktree deletion failed", "err", err)
			}
		}()
	}

	if len(problems) > 0 {
		return fmt.Errorf("history cleanup: %s", strings.Join(problems, "; "))
	}

	return nil
}

// writeGitError maps the engine's sentinel errors onto the API's error shape.
func (a *App) writeGitError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errProjectRequired), errors.Is(err, errWorktreeRequired):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errUnknownProject), errors.Is(err, errNoCheckout), errors.Is(err, errUnknownWorktree):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, gitflow.ErrUnknownRepository):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, gitflow.ErrUnknownRef):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, gitflow.ErrInvalidInput), errors.Is(err, gitflow.ErrEmptyMessage),
		errors.Is(err, gitflow.ErrNoStagedChanges), errors.Is(err, gitflow.ErrNothingToStage),
		errors.Is(err, gitflow.ErrTooFewCommits), errors.Is(err, gitflow.ErrCombineNotTip),
		errors.Is(err, gitflow.ErrCombineNotContiguous), errors.Is(err, gitflow.ErrCombineNotOnBranch),
		errors.Is(err, gitflow.ErrCombineMerge), errors.Is(err, gitflow.ErrCombineRoot),
		errors.Is(err, gitflow.ErrUnknownRemote), errors.Is(err, gitflow.ErrNoRemotes):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, gitflow.ErrOperationBusy), errors.Is(err, gitflow.ErrOperationPending),
		errors.Is(err, gitflow.ErrConflicts), errors.Is(err, gitflow.ErrDetachedHead),
		errors.Is(err, gitflow.ErrTargetDirty), errors.Is(err, gitflow.ErrNothingToSquash),
		errors.Is(err, gitflow.ErrUnrelated), errors.Is(err, gitflow.ErrNoPendingSquash),
		errors.Is(err, gitflow.ErrSquashConflicts), errors.Is(err, gitflow.ErrMergeConflicts),
		errors.Is(err, gitflow.ErrPublishedHistory),
		errors.Is(err, gitflow.ErrWorktreeDirty), errors.Is(err, gitflow.ErrDiverged),
		errors.Is(err, gitflow.ErrPushRejected), errors.Is(err, gitflow.ErrNoUpstream),
		errors.Is(err, gitflow.ErrNotCancellable), errors.Is(err, gitflow.ErrCommitReferenced),
		errors.Is(err, gitflow.ErrOrphanNotDeletable), errors.Is(err, gitflow.ErrNothingToAmend),
		errors.Is(err, gitflow.ErrTipChanged),
		errors.Is(err, gitflow.ErrNotFastForward), errors.Is(err, gitflow.ErrAlreadyUpToDate),
		errors.Is(err, gitflow.ErrInvalidMergeMode), errors.Is(err, gitflow.ErrTagExists),
		errors.Is(err, gitflow.ErrInvalidTag), errors.Is(err, gitflow.ErrTagRejected),
		errors.Is(err, gitflow.ErrMainWorktree), errors.Is(err, gitflow.ErrBranchCheckedOut),
		errors.Is(err, gitflow.ErrBranchNotMerged), errors.Is(err, gitflow.ErrPatchChanged),
		errors.Is(err, gitflow.ErrPatchUnsupported):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, gitflow.ErrUnknownOperation):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, gitflow.ErrFileNotInCommit), errors.Is(err, gitflow.ErrFileNotInCompare):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "could not complete the Git request")
	}
}
