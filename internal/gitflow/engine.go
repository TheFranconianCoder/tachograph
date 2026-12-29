// Package gitflow reads and mutates the project repository through the Git
// CLI. It never stores state of its own and never accepts a raw command line:
// callers pass validated paths, refs and options.
package gitflow

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/difft"
	"github.com/TheFranconianCoder/tachograph/internal/diffview"
)

const (
	// DefaultTimeout bounds one Git process.
	DefaultTimeout = 2 * time.Minute
	// DefaultGraphLimit is the default commit graph window.
	DefaultGraphLimit = 200
	// maxGraphLimit protects the process from an oversized window.
	maxGraphLimit = 1000
	// maxCompareCommits and maxCommitFiles bound a comparison payload.
	maxCompareCommits = 500
	maxCommitFiles    = 500
)

// ErrUnknownRepository means the path is not a Git repository worktree.
var ErrUnknownRepository = errors.New("unknown repository")

// ErrUnknownRef means a ref or hash does not resolve to a commit.
var ErrUnknownRef = errors.New("unknown ref")

// ErrFileNotInCommit means the requested path is not part of the change.
var ErrFileNotInCommit = errors.New("file not in commit")

// ErrInvalidInput means a ref, mode or path failed validation.
var ErrInvalidInput = errors.New("invalid input")

// ErrEmptyMessage means a commit was requested without a message.
var ErrEmptyMessage = errors.New("commit message is required")

// ErrNoStagedChanges means the index has nothing to commit.
var ErrNoStagedChanges = errors.New("no staged changes")

// ErrNothingToStage means the selected files do not match the change set.
var ErrNothingToStage = errors.New("no matching changes")

// ErrNotRevertable means the file is untracked or has no matching change.
var ErrNotRevertable = errors.New("file cannot be reverted")

// ErrNotIgnorable means the file is tracked or is not untracked in the worktree.
var ErrNotIgnorable = errors.New("file cannot be ignored")

// ErrNoCommit means a staged revert has no HEAD to restore from.
var ErrNoCommit = errors.New("repository has no commit")

// ErrDetachedHead means a commit was requested on a detached HEAD.
var ErrDetachedHead = errors.New("HEAD is detached")

// ErrOperationPending means a merge, squash, rebase or cherry-pick is in
// progress and must be finished or aborted outside Tachograph.
var ErrOperationPending = errors.New("git operation in progress")

// ErrConflicts means the index has unmerged entries. Tachograph does not
// resolve conflicts.
var ErrConflicts = errors.New("unmerged paths")

// ErrOperationBusy means another operation already holds the project slot.
var ErrOperationBusy = errors.New("another Git operation is running")

// ErrTargetDirty means the squash target has tracked changes.
var ErrTargetDirty = errors.New("squash target has uncommitted changes")

// ErrNothingToSquash means the source contributes no commits.
var ErrNothingToSquash = errors.New("source has no commits to squash")

// ErrUnrelated means the histories have no merge base.
var ErrUnrelated = errors.New("source and target have unrelated histories")

// ErrNoPendingSquash means there is no pending squash to abort.
var ErrNoPendingSquash = errors.New("no pending squash")

// ErrSquashConflicts means the squash stopped with unmerged paths. The
// operation keeps the pending state so AbortSquash can restore the target.
var ErrSquashConflicts = errors.New("squash stopped with conflicts")

// ErrTooFewCommits means the selection does not contain at least two commits.
var ErrTooFewCommits = errors.New("select at least two commits")

// ErrCombineNotTip means the selection does not end at the current branch tip.
var ErrCombineNotTip = errors.New("the selection must end at the branch tip")

// ErrCombineNotContiguous means the selection skips commits.
var ErrCombineNotContiguous = errors.New("the selected commits are not contiguous")

// ErrCombineNotOnBranch means a selected commit is not on the current branch.
var ErrCombineNotOnBranch = errors.New("a selected commit is not on the current branch")

// ErrCombineMerge means a merge commit is part of the selection.
var ErrCombineMerge = errors.New("merge commits cannot be combined")

// ErrCombineRoot means the selection reaches the root commit.
var ErrCombineRoot = errors.New("the root commit cannot be combined")

// ErrPublishedHistory means the selection contains commits that exist upstream.
var ErrPublishedHistory = errors.New("the selection contains published commits")

// ErrTipChanged means the branch tip moved after the caller selected it.
var ErrTipChanged = errors.New("the branch tip changed; reload and try again")

// ErrNoRemotes means the repository has no configured remote.
var ErrNoRemotes = errors.New("no remotes configured")

// ErrUnknownRemote means the requested remote is not configured.
var ErrUnknownRemote = errors.New("unknown remote")

// ErrNoUpstream means the branch tracking information is missing.
var ErrNoUpstream = errors.New("branch has no upstream")

// ErrWorktreeDirty means an operation needs a clean worktree.
var ErrWorktreeDirty = errors.New("worktree has uncommitted changes")

// ErrPatchChanged means the diff changed after the selection was previewed.
var ErrPatchChanged = errors.New("the patch changed; reload the file")

// ErrPatchUnsupported means the change cannot be staged line by line.
var ErrPatchUnsupported = errors.New("partial staging is unavailable for this change")

// ErrDiverged means the local branch and its upstream both advanced.
var ErrDiverged = errors.New("branch and upstream have diverged")

// ErrPushRejected means the remote rejected a non-fast-forward update.
var ErrPushRejected = errors.New("push was rejected as non-fast-forward")

// ErrPushHookRejected means a Git hook rejected the push before the remote
// accepted it. It is not a non-fast-forward update.
var ErrPushHookRejected = errors.New("push rejected by a Git hook")

// ErrAuthRequired means Git could not authenticate without a terminal prompt.
var ErrAuthRequired = errors.New("git authentication is required")

// ErrNotCancellable means the operation already started a write.
var ErrNotCancellable = errors.New("operation cannot be cancelled")

// ErrUnknownOperation means the operation id is not in the manager.
var ErrUnknownOperation = errors.New("unknown operation")

// Options configures the engine.
type Options struct {
	Diff        difft.Tool
	TabWidth    int
	Timeout     time.Duration
	OutputLimit int
	// CacheDir persists the parsed project graph so a reload only reads new
	// commits. An empty directory disables the cache.
	CacheDir string
}

// Engine runs read and write Git operations for project repositories.
type Engine struct {
	renderer    diffview.Renderer
	timeout     time.Duration
	outputLimit int
	cacheDir    string

	cacheMu    sync.Mutex
	cacheLocks map[string]*sync.Mutex
}

// NewEngine builds an engine with the app's diff renderer and timeout.
func NewEngine(opts Options) *Engine {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	outputLimit := opts.OutputLimit
	if outputLimit <= 0 {
		outputLimit = 64 * 1024
	}

	return &Engine{
		renderer:    diffview.Renderer{Tool: opts.Diff, TabWidth: opts.TabWidth},
		timeout:     timeout,
		outputLimit: outputLimit,
		cacheDir:    strings.TrimSpace(opts.CacheDir),
		cacheLocks:  make(map[string]*sync.Mutex),
	}
}

// ProjectID is the stable, path-free project identity. It is the first 12 hex
// characters of SHA-1 over the cleaned common Git directory.
func ProjectID(commonDir string) string {
	cleaned := filepath.Clean(strings.TrimSpace(commonDir))
	if cleaned == "" || cleaned == "." {
		return ""
	}
	sum := sha1.Sum([]byte(cleaned))

	return hex.EncodeToString(sum[:])[:12]
}

// context applies the engine timeout when the caller has no tighter deadline.
func (e *Engine) context(ctx context.Context) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= e.timeout {
		return context.WithCancel(ctx)
	}

	return context.WithTimeout(ctx, e.timeout)
}

func (e *Engine) env() []string {
	// The app has no terminal to hand to Git. An editor (tag.gpgSign, a merge
	// message, a rebase todo) would block the operation forever, so every git
	// invocation runs with the interactive paths disabled. Credentials are
	// covered by GIT_TERMINAL_PROMPT=0 plus the user's credential helper.
	return []string{
		"LC_ALL=C",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_EDITOR=true",
		"GIT_SEQUENCE_EDITOR=true",
		"GIT_MERGE_AUTOEDIT=no",
	}
}

// commandEnv returns the process environment for a Git command with PWD set to
// its worktree. Hooks inherit both the process directory and PWD, so tools such
// as mise resolve the worktree's own project configuration.
func (e *Engine) commandEnv(dir string) []string {
	absolute, err := filepath.Abs(dir)
	if err == nil {
		dir = absolute
	}
	environment := make([]string, 0, len(os.Environ())+len(e.env())+1)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "PWD=") {
			continue
		}
		environment = append(environment, entry)
	}
	environment = append(environment, e.env()...)
	environment = append(environment, "PWD="+filepath.Clean(dir))

	return environment
}

// read runs a read-only probe with --no-optional-locks so a background read
// does not write the index.
func (e *Engine) read(ctx context.Context, dir string, args ...string) (string, error) {
	return e.run(ctx, dir, append([]string{"--no-optional-locks"}, args...)...)
}

// runMerged runs git and returns stdout and stderr as one trimmed string.
// Commit hooks print to stderr, so a hook's message would otherwise be missing
// from the operation log and the details view.
func (e *Engine) runMerged(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := e.context(ctx)
	defer cancel()
	stdout, stderr, err := e.raw(ctx, dir, args...)
	output := strings.TrimSpace(stdout)
	if text := strings.TrimSpace(stderr); text != "" {
		if output != "" {
			output += "\n"
		}
		output += text
	}
	if err != nil {
		return output, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}

	return output, nil
}

// runStatus is read for commands where exit code 1 is a normal answer.
func (e *Engine) runStatus(ctx context.Context, dir string, args ...string) (string, int, error) {
	ctx, cancel := e.context(ctx)
	defer cancel()
	stdout, stderr, err := e.raw(ctx, dir, args...)
	if err == nil {
		return strings.TrimSpace(stdout), 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return strings.TrimSpace(stdout), exit.ExitCode(), nil
	}

	return strings.TrimSpace(stdout), -1, fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr))
}

// run executes git and returns trimmed stdout. A non-zero exit is an error
// carrying Git's stderr.
func (e *Engine) run(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := e.context(ctx)
	defer cancel()
	stdout, stderr, err := e.raw(ctx, dir, args...)
	if err != nil {
		message := strings.TrimSpace(stderr)
		if message == "" {
			message = strings.TrimSpace(stdout)
		}

		return strings.TrimSpace(stdout), fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, message)
	}

	return strings.TrimSpace(stdout), nil
}

func (e *Engine) raw(ctx context.Context, dir string, args ...string) (string, string, error) {
	return e.rawInput(ctx, dir, "", args...)
}

// rawInput is raw with a caller-provided stdin. It is used for patch
// application, where the patch never appears in the process arguments.
func (e *Engine) rawInput(ctx context.Context, dir, input string, args ...string) (string, string, error) {
	if absolute, err := filepath.Abs(dir); err == nil {
		dir = absolute
	}
	// log.showSignature would print verification text before the
	// machine-readable format and corrupt every parser. Signatures are read
	// explicitly with %G? instead.
	command := exec.CommandContext(ctx, "git", append([]string{"-c", "log.showSignature=false", "-C", dir}, args...)...)
	// Git changes to the worktree for -C, but setting Dir as well keeps hooks
	// and child processes in the target worktree even if the command shape
	// changes. PWD is updated to match because mise reads it alongside cwd.
	command.Dir = dir
	command.Env = e.commandEnv(dir)
	command.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()

	return stdout.String(), stderr.String(), err
}

// runInput executes git with stdin and returns trimmed stdout. A non-zero exit
// is an error carrying Git's stderr.
func (e *Engine) runInput(ctx context.Context, dir, input string, args ...string) (string, error) {
	ctx, cancel := e.context(ctx)
	defer cancel()
	stdout, stderr, err := e.rawInput(ctx, dir, input, args...)
	if err != nil {
		message := strings.TrimSpace(stderr)
		if message == "" {
			message = strings.TrimSpace(stdout)
		}

		return strings.TrimSpace(stdout), fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, message)
	}

	return strings.TrimSpace(stdout), nil
}

// resolveProject resolves any worktree path of a project to its common Git
// directory and main worktree.
func (e *Engine) resolveProject(ctx context.Context, path string) (ProjectRef, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return ProjectRef{}, fmt.Errorf("%w: empty path", ErrUnknownRepository)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return ProjectRef{}, fmt.Errorf("%w: %s", ErrUnknownRepository, path)
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return ProjectRef{}, fmt.Errorf("%w: %s", ErrUnknownRepository, absolute)
	}

	commonDir, err := e.read(ctx, absolute, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ProjectRef{}, fmt.Errorf("%w: %s", ErrUnknownRepository, absolute)
	}
	commonDir = filepath.Clean(strings.TrimSpace(commonDir))
	if commonDir == "" {
		return ProjectRef{}, fmt.Errorf("%w: %s", ErrUnknownRepository, absolute)
	}

	worktrees, err := e.worktreeList(ctx, absolute)
	if err != nil {
		return ProjectRef{}, err
	}
	mainWorktree := ""
	if len(worktrees) > 0 {
		mainWorktree = worktrees[0].Path
	}
	name := filepath.Base(mainWorktree)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = filepath.Base(filepath.Dir(commonDir))
	}

	return ProjectRef{
		ID:           ProjectID(commonDir),
		Name:         name,
		CommonDir:    commonDir,
		MainWorktree: mainWorktree,
	}, nil
}

// parseNUL splits a NUL-separated record into exactly count fields.
func parseNUL(line string, count int) []string {
	parts := strings.SplitN(line, "\x00", count)
	if len(parts) != count {
		return nil
	}

	return parts
}

func parseInt(value string) int {
	number, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0
	}

	return number
}
