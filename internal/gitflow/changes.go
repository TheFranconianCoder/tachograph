package gitflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/TheFranconianCoder/tachograph/internal/diffview"
)

// ChangeFile is one path in the worktree's staged, unstaged or untracked set.
// A path can be both staged and unstaged; the flags say which side applies.
type ChangeFile struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"`
	Staged    bool   `json:"staged"`
	Unstaged  bool   `json:"unstaged"`
	Untracked bool   `json:"untracked"`
}

// Diff is one rendered patch from the worktree or index.
type Diff struct {
	Patch     string `json:"patch"`
	DiffTool  string `json:"diffTool"`
	Truncated bool   `json:"truncated"`
}

// Result is the visible outcome of a local write operation. The manager adds
// the operation identity and timestamps.
type Result struct {
	State      string   `json:"state"`
	Output     string   `json:"output,omitempty"`
	Commit     string   `json:"commit,omitempty"`
	Checkpoint string   `json:"checkpoint,omitempty"`
	Conflicts  []string `json:"conflicts,omitempty"`
	// Removed lists commits that are no longer reachable after a cleanup. The
	// UI removes them from the current graph before the full reload arrives.
	Removed []string `json:"removed,omitempty"`
	// Sync results carry the branch context so the CLI and UI can describe
	// what moved without parsing Git's output.
	Branch      string   `json:"branch,omitempty"`
	Upstream    string   `json:"upstream,omitempty"`
	RemovedRefs []string `json:"removedRefs,omitempty"`
	Ahead       int      `json:"ahead,omitempty"`
	Behind      int      `json:"behind,omitempty"`
}

// Changes lists staged, unstaged and untracked files of one worktree.
func (e *Engine) Changes(ctx context.Context, worktreePath string) ([]ChangeFile, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return nil, err
	}
	output, err := e.read(ctx, dir, "status", "--porcelain=v2", "--branch", "--untracked-files=all", "-z")
	if err != nil {
		return nil, fmt.Errorf("read changes: %w", err)
	}
	changes := parseChanges(output)

	return changes, nil
}

// Diff renders one file or the whole change set. An untracked file is diffed
// against the null device because it has no index entry.
func (e *Engine) Diff(ctx context.Context, worktreePath, file string, staged bool) (Diff, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Diff{}, err
	}
	files := []string{}
	if strings.TrimSpace(file) != "" {
		cleaned, ok := cleanFilePath(file)
		if !ok {
			return Diff{}, fmt.Errorf("%w: file must be a relative path inside the worktree", ErrInvalidInput)
		}
		files = []string{cleaned}
		file = cleaned
	}

	request := diffview.Request{Dir: dir, Files: files}
	switch {
	case staged:
		request.Staged = true
	case file != "" && !e.isTracked(ctx, dir, file):
		request.Untracked = file
	default:
		request.Worktree = true
	}

	rendered, err := e.renderer.Render(ctx, request)
	if err != nil {
		return Diff{}, fmt.Errorf("render changes: %w", err)
	}

	return Diff{Patch: rendered.Patch, DiffTool: rendered.Tool, Truncated: rendered.Truncated}, nil
}

// Stage adds explicit paths to the index. all stages the whole worktree with
// one repository-wide add, including deletions, renames and untracked files;
// ignored files are never included.
func (e *Engine) Stage(ctx context.Context, worktreePath string, files []string, all bool) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	changes, err := e.Changes(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if all {
		count := 0
		for _, change := range changes {
			if change.Unstaged {
				count++
			}
		}
		if count == 0 {
			return Result{}, ErrNothingToStage
		}
		if _, err := e.run(ctx, dir, "add", "-A", "--", "."); err != nil {
			return Result{}, fmt.Errorf("stage files: %w", err)
		}

		return Result{State: "succeeded", Output: fmt.Sprintf("staged %d %s", count, plural(count, "file", "files"))}, nil
	}
	selected, err := selectChanges(changes, files, false)
	if err != nil {
		return Result{}, err
	}
	if _, err := e.run(ctx, dir, append([]string{"add", "--"}, selected...)...); err != nil {
		return Result{}, fmt.Errorf("stage files: %w", err)
	}

	return Result{State: "succeeded", Output: fmt.Sprintf("staged %d %s", len(selected), plural(len(selected), "file", "files"))}, nil
}

// Unstage removes explicit paths from the index. all unstages the whole
// worktree with one repository-wide reset. A repository without HEAD falls
// back to `git rm --cached`.
func (e *Engine) Unstage(ctx context.Context, worktreePath string, files []string, all bool) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	changes, err := e.Changes(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if all {
		count := 0
		for _, change := range changes {
			if change.Staged {
				count++
			}
		}
		if count == 0 {
			return Result{}, ErrNothingToStage
		}
		hasHead := true
		if _, code, err := e.runStatus(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil || code != 0 {
			hasHead = false
		}
		var args []string
		if hasHead {
			args = []string{"reset", "-q", "HEAD", "--", "."}
		} else {
			args = []string{"rm", "--cached", "-q", "-r", "--", "."}
		}
		if _, err := e.run(ctx, dir, args...); err != nil {
			return Result{}, fmt.Errorf("unstage files: %w", err)
		}

		return Result{State: "succeeded", Output: fmt.Sprintf("unstaged %d %s", count, plural(count, "file", "files"))}, nil
	}
	selected, err := selectChanges(changes, files, true)
	if err != nil {
		return Result{}, err
	}

	hasHead := true
	if _, code, err := e.runStatus(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil || code != 0 {
		hasHead = false
	}
	var args []string
	if hasHead {
		args = append([]string{"reset", "-q", "HEAD", "--"}, selected...)
	} else {
		args = append([]string{"rm", "--cached", "-q", "--"}, selected...)
	}
	if _, err := e.run(ctx, dir, args...); err != nil {
		return Result{}, fmt.Errorf("unstage files: %w", err)
	}

	return Result{State: "succeeded", Output: fmt.Sprintf("unstaged %d %s", len(selected), plural(len(selected), "file", "files"))}, nil
}

// Commit commits the index with one message. It never adds files implicitly and
// never bypasses hooks or signing.
func (e *Engine) Commit(ctx context.Context, worktreePath, message string) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return Result{}, ErrEmptyMessage
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	if _, code, err := e.runStatus(ctx, dir, "symbolic-ref", "-q", "HEAD"); err != nil || code != 0 {
		return Result{}, ErrDetachedHead
	}

	staged, err := e.read(ctx, dir, "diff", "--cached", "--name-only", "-z")
	if err != nil {
		return Result{}, fmt.Errorf("read staged changes: %w", err)
	}
	if strings.TrimSpace(staged) == "" {
		return Result{}, ErrNoStagedChanges
	}

	output, err := e.runMerged(ctx, dir, "commit", "-m", message)
	if err != nil {
		// Git sends a hook's output to stderr. Keep both streams so the
		// operation log and the details dialog show what the hook printed.
		return Result{Output: output}, fmt.Errorf("commit: %w", err)
	}
	head, err := e.read(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return Result{}, fmt.Errorf("read committed revision: %w", err)
	}

	return Result{State: "succeeded", Output: output, Commit: strings.TrimSpace(head)}, nil
}

func parseChanges(output string) []ChangeFile {
	tokens := strings.Split(output, "\x00")
	changes := make([]ChangeFile, 0, len(tokens))
	for index := 0; index < len(tokens); index++ {
		record := tokens[index]
		if record == "" {
			continue
		}
		switch record[0] {
		case '1':
			fields := strings.SplitN(record, " ", 9)
			if len(fields) != 9 {
				continue
			}
			file := ChangeFile{Path: fields[8]}
			applyXY(&file, fields[1])
			changes = append(changes, file)
		case '2':
			fields := strings.SplitN(record, " ", 10)
			if len(fields) != 10 || index+1 >= len(tokens) {
				continue
			}
			index++
			file := ChangeFile{Path: fields[9], OldPath: tokens[index]}
			applyXY(&file, fields[1])
			changes = append(changes, file)
		case 'u':
			fields := strings.SplitN(record, " ", 11)
			if len(fields) != 11 {
				continue
			}
			changes = append(changes, ChangeFile{Path: fields[10], Status: "U", Unstaged: true})
		case '?':
			fields := strings.SplitN(record, " ", 2)
			if len(fields) != 2 {
				continue
			}
			changes = append(changes, ChangeFile{Path: fields[1], Status: "?", Untracked: true, Unstaged: true})
		}
	}
	sort.SliceStable(changes, func(i, j int) bool {
		return changes[i].Path < changes[j].Path
	})

	return changes
}

func applyXY(file *ChangeFile, xy string) {
	if len(xy) < 2 {
		return
	}
	if xy[0] != '.' && xy[0] != ' ' {
		file.Staged = true
		file.Status = string(xy[0])
	}
	if xy[1] != '.' && xy[1] != ' ' {
		file.Unstaged = true
		if file.Status == "" || file.Status == "?" {
			file.Status = string(xy[1])
		}
	}
}

func selectChanges(changes []ChangeFile, files []string, staged bool) ([]string, error) {
	eligible := make(map[string]bool, len(changes))
	for _, change := range changes {
		if staged && !change.Staged {
			continue
		}
		eligible[change.Path] = true
	}

	selected := []string{}
	seen := make(map[string]bool)
	for _, value := range files {
		cleaned, ok := cleanFilePath(value)
		if !ok {
			return nil, fmt.Errorf("%w: file must be a relative path inside the worktree", ErrInvalidInput)
		}
		if !eligible[cleaned] {
			return nil, fmt.Errorf("%w: %s is not part of the change set", ErrInvalidInput, cleaned)
		}
		if seen[cleaned] {
			continue
		}
		seen[cleaned] = true
		selected = append(selected, cleaned)
	}
	if len(selected) == 0 {
		return nil, ErrNothingToStage
	}

	return selected, nil
}

// worktreeDir verifies that path is a repository root and returns its cleaned
// absolute form.
func (e *Engine) worktreeDir(ctx context.Context, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("%w: empty path", ErrUnknownRepository)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrUnknownRepository, path)
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: %s", ErrUnknownRepository, absolute)
	}
	root, err := e.read(ctx, absolute, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrUnknownRepository, absolute)
	}
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" {
		return "", fmt.Errorf("%w: %s", ErrUnknownRepository, absolute)
	}

	return root, nil
}

// ensureMutable rejects a worktree while another Git operation owns it. The
// first release does not resolve conflicts or continue a squash.
func (e *Engine) ensureMutable(ctx context.Context, dir string) error {
	conflicts, err := e.conflictPaths(ctx, dir)
	if err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return &ConflictError{Paths: conflicts}
	}
	marker, err := e.operationInProgress(ctx, dir)
	if err != nil {
		return err
	}
	if marker != "" {
		return fmt.Errorf("%w: %s is in progress; finish or abort it in a terminal", ErrOperationPending, marker)
	}

	return nil
}

// operationInProgress returns a human label for a pending merge, squash,
// rebase or cherry-pick.
func (e *Engine) operationInProgress(ctx context.Context, dir string) (string, error) {
	gitDir, err := e.read(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", fmt.Errorf("resolve git directory: %w", err)
	}
	gitDir = filepath.Clean(strings.TrimSpace(gitDir))
	for _, marker := range []struct {
		name  string
		label string
		dir   bool
	}{
		{"SQUASH_MSG", "a squash merge", false},
		{"MERGE_HEAD", "a merge", false},
		{"CHERRY_PICK_HEAD", "a cherry-pick", false},
		{"rebase-merge", "a rebase", true},
		{"rebase-apply", "a rebase", true},
	} {
		path := filepath.Join(gitDir, marker.name)
		info, statErr := os.Stat(path)
		if statErr != nil {
			continue
		}
		if marker.dir && info.IsDir() || !marker.dir && !info.IsDir() {
			return marker.label, nil
		}
	}

	return "", nil
}

func (e *Engine) conflictPaths(ctx context.Context, dir string) ([]string, error) {
	output, err := e.read(ctx, dir, "ls-files", "-u", "-z")
	if err != nil {
		// An unmerged index is not an error here; a failed probe is.
		if strings.Contains(err.Error(), "exit status 1") {
			return nil, nil
		}

		return nil, fmt.Errorf("read unmerged paths: %w", err)
	}
	seen := make(map[string]bool)
	paths := []string{}
	for _, record := range strings.Split(output, "\x00") {
		if record == "" {
			continue
		}
		tab := strings.IndexByte(record, '\t')
		if tab < 0 || tab+1 >= len(record) {
			continue
		}
		path := record[tab+1:]
		if seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	sort.Strings(paths)

	return paths, nil
}

func (e *Engine) isTracked(ctx context.Context, dir, file string) bool {
	_, code, err := e.runStatus(ctx, dir, "ls-files", "--error-unmatch", "--", file)

	return err == nil && code == 0
}

func plural(count int, singular, plural string) string {
	if count == 1 {
		return singular
	}

	return plural
}

// ConflictError carries the unmerged paths and matches ErrConflicts.
type ConflictError struct {
	Paths []string
}

func (e *ConflictError) Error() string {
	if len(e.Paths) == 0 {
		return ErrConflicts.Error()
	}

	return fmt.Sprintf("%s: %s", ErrConflicts, strings.Join(e.Paths, ", "))
}

func (e *ConflictError) Is(target error) bool {
	return target == ErrConflicts
}

var _ error = (*ConflictError)(nil)
