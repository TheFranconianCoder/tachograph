package gitflow

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ProjectRef identifies the repository behind a path.
type ProjectRef struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CommonDir    string `json:"commonDir"`
	MainWorktree string `json:"mainWorktree"`
}

// Branch is one local or remote-tracking branch, independent of a checkout.
type Branch struct {
	Name         string `json:"name"`
	Ref          string `json:"ref"`
	Commit       string `json:"commit"`
	Subject      string `json:"subject"`
	Author       string `json:"author"`
	Time         string `json:"time"`
	Upstream     string `json:"upstream,omitempty"`
	UpstreamGone bool   `json:"upstreamGone,omitempty"`
	Ahead        int    `json:"ahead,omitempty"`
	Behind       int    `json:"behind,omitempty"`
	// MainAhead is the number of commits on the main branch that this local
	// branch does not contain. It is the reverse-merge distance the Changes
	// tab offers as "from main" and is set only for branches checked out in a
	// worktree.
	MainAhead    int    `json:"mainAhead,omitempty"`
	WorktreePath string `json:"worktreePath,omitempty"`
	Current      bool   `json:"current,omitempty"`
	Main         bool   `json:"main,omitempty"`
	Remote       bool   `json:"remote,omitempty"`
}

// WorktreeState summarizes the Git state of one worktree.
type WorktreeState struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Time   string `json:"time,omitempty"`
	// Dirty is broad: any staged, unstaged, unmerged or untracked entry. It
	// drives the status marker, the active-project filter, the deletion force
	// check and push-all eligibility.
	Dirty bool `json:"dirty"`
	// Modified is narrow: staged or unstaged changes to tracked files and
	// unmerged entries. Untracked files alone leave it false. Pull, squash and
	// merge gate on it because the engine's targetClean accepts untracked
	// files.
	Modified   bool     `json:"modified"`
	Conflicts  []string `json:"conflicts"`
	Squash     bool     `json:"squash"`
	Merge      bool     `json:"merge"`
	Rebase     bool     `json:"rebase"`
	CherryPick bool     `json:"cherryPick"`
}

// Operation is one queued or finished Git operation. The manager fills it in;
// the inventory reports the current list.
type Operation struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Project    string `json:"project"`
	Worktree   string `json:"worktree,omitempty"`
	State      string `json:"state"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
	Checkpoint string `json:"checkpoint,omitempty"`
	Message    string `json:"message,omitempty"`
	Output     string `json:"output,omitempty"`
	// FullOutput and OutputTruncated back the on-demand detail endpoint. They
	// stay out of every status frame and SSE payload.
	FullOutput      string   `json:"-"`
	OutputTruncated bool     `json:"-"`
	Commit          string   `json:"commit,omitempty"`
	ExitCode        int      `json:"exitCode,omitempty"`
	Conflicts       []string `json:"conflicts,omitempty"`
	Removed         []string `json:"removed,omitempty"`
	Error           string   `json:"error,omitempty"`
	Branch          string   `json:"branch,omitempty"`
	Upstream        string   `json:"upstream,omitempty"`
	RemovedRefs     []string `json:"removedRefs,omitempty"`
	Ahead           int      `json:"ahead,omitempty"`
	Behind          int      `json:"behind,omitempty"`
}

// Inventory is the read-only project view behind the Git drawer.
type Inventory struct {
	Project    ProjectRef        `json:"project"`
	Remotes    []string          `json:"remotes"`
	RemoteURLs map[string]string `json:"remoteUrls,omitempty"`
	Branches   []Branch          `json:"branches"`
	Tags       []string          `json:"tags,omitempty"`
	Worktrees  []WorktreeState   `json:"worktrees"`
	Operations []Operation       `json:"operations"`
}

type worktreeEntry struct {
	Path     string
	Head     string
	Branch   string
	Detached bool
}

// Inventory lists branches, worktrees, remotes and the Git operation state of a
// project. Any worktree path of the project is accepted.
func (e *Engine) Inventory(ctx context.Context, projectPath string) (Inventory, error) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return Inventory{}, err
	}
	if project.MainWorktree == "" {
		return Inventory{}, fmt.Errorf("%w: project has no checkout", ErrUnknownRepository)
	}

	entries, err := e.worktreeList(ctx, project.MainWorktree)
	if err != nil {
		return Inventory{}, err
	}
	remotes, err := e.remotes(ctx, project.MainWorktree)
	if err != nil {
		return Inventory{}, err
	}
	remoteURLs, err := e.remoteURLs(ctx, project.MainWorktree, remotes)
	if err != nil {
		return Inventory{}, err
	}
	branches, err := e.branches(ctx, project.MainWorktree, entries, project.MainWorktree)
	if err != nil {
		return Inventory{}, err
	}
	worktrees := make([]WorktreeState, 0, len(entries))
	branchTimes := make(map[string]string, len(branches))
	for _, branch := range branches {
		if !branch.Remote {
			branchTimes[branch.Name] = branch.Time
		}
	}
	for _, entry := range entries {
		state := e.worktreeState(ctx, entry)
		state.Time = branchTimes[entry.Branch]
		worktrees = append(worktrees, state)
	}
	sortWorktreesByAge(worktrees, project.MainWorktree)
	refs, err := e.graphRefTip(ctx, project.MainWorktree)
	if err != nil {
		return Inventory{}, err
	}
	tags := refs.Tags

	return Inventory{
		Project:    project,
		Remotes:    remotes,
		RemoteURLs: remoteURLs,
		Branches:   branches,
		Tags:       tags,
		Worktrees:  worktrees,
		Operations: []Operation{},
	}, nil
}

func (e *Engine) worktreeList(ctx context.Context, dir string) ([]worktreeEntry, error) {
	output, err := e.read(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("list worktrees: %w", err)
	}

	var entries []worktreeEntry
	var current *worktreeEntry
	appendCurrent := func() {
		if current != nil && current.Path != "" {
			entries = append(entries, *current)
		}
	}
	for _, line := range strings.Split(output, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			appendCurrent()
			current = &worktreeEntry{Path: filepath.Clean(strings.TrimPrefix(line, "worktree "))}
		case current == nil:
			continue
		case strings.HasPrefix(line, "HEAD "):
			current.Head = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case strings.HasPrefix(line, "branch refs/heads/"):
			current.Branch = strings.TrimPrefix(line, "branch refs/heads/")
		case line == "detached":
			current.Detached = true
		}
	}
	appendCurrent()

	return entries, nil
}

// RemoteURLs returns the configured URL of every remote of a project.
func (e *Engine) RemoteURLs(ctx context.Context, projectPath string) (map[string]string, error) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return nil, err
	}
	if project.MainWorktree == "" {
		return nil, fmt.Errorf("%w: project has no checkout", ErrUnknownRepository)
	}
	remotes, err := e.remotes(ctx, project.MainWorktree)
	if err != nil {
		return nil, err
	}

	return e.remoteURLs(ctx, project.MainWorktree, remotes)
}

func (e *Engine) remoteURLs(ctx context.Context, dir string, remotes []string) (map[string]string, error) {
	urls := make(map[string]string, len(remotes))
	for _, remote := range remotes {
		url, err := e.read(ctx, dir, "remote", "get-url", remote)
		if err != nil {
			continue
		}
		urls[remote] = sanitizeRemoteURL(strings.TrimSpace(url))
	}

	return urls, nil
}

// sanitizeRemoteURL removes credentials before a remote URL is exposed over
// the API. The UI only needs the host and repository path.
func sanitizeRemoteURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return value
	}
	switch parsed.Scheme {
	case "http", "https":
		parsed.User = nil

		return parsed.String()
	case "ssh":
		if parsed.User != nil {
			parsed.User = url.User(parsed.User.Username())
		}

		return parsed.String()
	default:
		return value
	}
}

func (e *Engine) remotes(ctx context.Context, dir string) ([]string, error) {
	output, err := e.read(ctx, dir, "remote")
	if err != nil {
		return nil, fmt.Errorf("list remotes: %w", err)
	}
	remotes := []string{}
	for _, line := range strings.Split(output, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			remotes = append(remotes, name)
		}
	}
	sort.Strings(remotes)

	return remotes, nil
}

func (e *Engine) branches(ctx context.Context, dir string, entries []worktreeEntry, mainWorktree string) ([]Branch, error) {
	format := strings.Join([]string{
		"%(refname)",
		"%(objectname)",
		"%(authorname)",
		"%(authordate:iso-strict)",
		"%(subject)",
		"%(upstream:short)",
		"%(upstream:track)",
		"%(symref)",
	}, "%00")
	output, err := e.read(ctx, dir, "for-each-ref", "--format="+format, "refs/heads", "refs/remotes")
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}

	branchByRef := make(map[string]int)
	branches := make([]Branch, 0)
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := parseNUL(line, 8)
		if fields == nil {
			continue
		}
		ref := fields[0]
		if fields[7] != "" {
			// A symbolic ref such as origin/HEAD points at another branch and
			// is not a branch of its own.
			continue
		}
		branch := Branch{
			Ref:      ref,
			Commit:   fields[1],
			Author:   fields[2],
			Time:     fields[3],
			Subject:  fields[4],
			Upstream: fields[5],
		}
		switch {
		case strings.HasPrefix(ref, "refs/heads/"):
			branch.Name = strings.TrimPrefix(ref, "refs/heads/")
		case strings.HasPrefix(ref, "refs/remotes/"):
			branch.Name = strings.TrimPrefix(ref, "refs/remotes/")
			branch.Remote = true
		default:
			continue
		}
		branch.Ahead, branch.Behind, branch.UpstreamGone = parseTrack(fields[6])
		branchByRef[ref] = len(branches)
		branches = append(branches, branch)
	}

	mainBranch := ""
	for _, entry := range entries {
		if samePath(entry.Path, mainWorktree) {
			mainBranch = entry.Branch
		}
	}
	for _, entry := range entries {
		if entry.Branch == "" {
			continue
		}
		index, ok := branchByRef["refs/heads/"+entry.Branch]
		if !ok {
			continue
		}
		branches[index].WorktreePath = entry.Path
		branches[index].Current = true
	}
	for i := range branches {
		if !branches[i].Remote && branches[i].Name == mainBranch {
			branches[i].Main = true
		}
	}
	// Only a branch checked out in a worktree has a Changes view and a merge
	// target. The range excludes commits the branch already contains, so an
	// integrated main branch reports zero.
	if mainBranch != "" {
		mainRef := "refs/heads/" + mainBranch
		for i := range branches {
			branch := &branches[i]
			if branch.Remote || branch.WorktreePath == "" || branch.Name == mainBranch {
				continue
			}
			output, err := e.read(ctx, dir, "rev-list", "--count", "refs/heads/"+branch.Name+".."+mainRef)
			if err != nil {
				continue
			}
			branch.MainAhead = parseInt(output)
		}
	}

	sortBranchesByAge(branches)

	return branches, nil
}

// sortBranchesByAge pins the main branch to the top and orders the rest by the
// author time of their tip commit, newest first. Local branches win a tie.
func sortBranchesByAge(branches []Branch) {
	sort.SliceStable(branches, func(i, j int) bool {
		if branches[i].Main != branches[j].Main {
			return branches[i].Main
		}
		left, right := parseBranchTime(branches[i].Time), parseBranchTime(branches[j].Time)
		if !left.Equal(right) {
			return left.After(right)
		}
		if branches[i].Remote != branches[j].Remote {
			return !branches[i].Remote
		}

		return branches[i].Name < branches[j].Name
	})
}

// sortWorktreesByAge pins the main worktree to the top and orders the remaining
// worktrees by the author time of their tip commit, newest first.
func sortWorktreesByAge(worktrees []WorktreeState, mainWorktree string) {
	sort.SliceStable(worktrees, func(i, j int) bool {
		leftMain := samePath(worktrees[i].Path, mainWorktree)
		rightMain := samePath(worktrees[j].Path, mainWorktree)
		if leftMain != rightMain {
			return leftMain
		}
		left, right := parseBranchTime(worktrees[i].Time), parseBranchTime(worktrees[j].Time)
		if !left.Equal(right) {
			return left.After(right)
		}

		return worktrees[i].Path < worktrees[j].Path
	})
}

func parseBranchTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}

	return parsed
}

// parseTrack reads Git's upstream track string, for example
// "[ahead 2, behind 1]" or "[gone]".
func parseTrack(value string) (ahead, behind int, gone bool) {
	for _, part := range strings.Split(strings.Trim(value, "[]"), ",") {
		part = strings.TrimSpace(part)
		fields := strings.Fields(part)
		if len(fields) == 1 && fields[0] == "gone" {
			gone = true

			continue
		}
		if len(fields) != 2 {
			continue
		}
		switch fields[0] {
		case "ahead":
			ahead = parseInt(fields[1])
		case "behind":
			behind = parseInt(fields[1])
		}
	}

	return ahead, behind, gone
}

func (e *Engine) worktreeState(ctx context.Context, entry worktreeEntry) WorktreeState {
	state := WorktreeState{
		Path:      entry.Path,
		Branch:    entry.Branch,
		Conflicts: []string{},
	}
	if state.Branch == "" {
		state.Branch = "detached"
	}

	if gitDir, err := e.read(ctx, entry.Path, "rev-parse", "--absolute-git-dir"); err == nil {
		gitDir = strings.TrimSpace(gitDir)
		state.Squash = fileExists(filepath.Join(gitDir, "SQUASH_MSG"))
		state.Merge = fileExists(filepath.Join(gitDir, "MERGE_HEAD"))
		state.CherryPick = fileExists(filepath.Join(gitDir, "CHERRY_PICK_HEAD"))
		state.Rebase = dirExists(filepath.Join(gitDir, "rebase-merge")) || dirExists(filepath.Join(gitDir, "rebase-apply"))
	}

	if info, err := os.Stat(entry.Path); err != nil || !info.IsDir() {
		return state
	}
	output, err := e.read(ctx, entry.Path, "status", "--porcelain=v2", "--branch", "--untracked-files=normal")
	if err != nil {
		return state
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		state.Dirty = true
		if porcelainModified(line) {
			state.Modified = true
		}
		if strings.HasPrefix(line, "u ") {
			if fields := strings.SplitN(line, " ", 11); len(fields) == 11 {
				state.Conflicts = append(state.Conflicts, fields[10])
			}
		}
	}

	return state
}

// porcelainModified reports whether a porcelain v2 status line describes a
// tracked change. Ordinary (1), renamed/copied (2) and unmerged (u) entries
// count; headers (#), untracked (?) and ignored (!) lines do not.
func porcelainModified(line string) bool {
	if len(line) < 2 || line[1] != ' ' {
		return false
	}
	switch line[0] {
	case '1', '2', 'u':
		return true
	default:
		return false
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)

	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.IsDir()
}

func samePath(left, right string) bool {
	if left == "" || right == "" {
		return false
	}

	return filepath.Clean(left) == filepath.Clean(right)
}
