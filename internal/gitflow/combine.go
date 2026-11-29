package gitflow

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// CombineOptions rewrites a contiguous run of commits at the current branch
// tip into one ordinary commit.
type CombineOptions struct {
	Path           string
	Commits        []string
	Message        string
	AllowPublished bool
}

// CombinePreview validates a commit selection and describes the new commit.
type CombinePreview struct {
	Path             string   `json:"path"`
	Branch           string   `json:"branch"`
	Head             string   `json:"head"`
	Parent           string   `json:"parent"`
	Commits          []Commit `json:"commits"`
	SuggestedMessage string   `json:"suggestedMessage,omitempty"`
	Clean            bool     `json:"clean"`
	Published        bool     `json:"published"`
}

// CombinePreview inspects the selected commits. The first release only combines
// a contiguous run that ends at the current branch tip: that keeps the rewrite
// a reset and commit, without replaying later commits or handling conflicts.
func (e *Engine) CombinePreview(ctx context.Context, path string, commits []string) (CombinePreview, error) {
	dir, err := e.worktreeDir(ctx, path)
	if err != nil {
		return CombinePreview{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return CombinePreview{}, err
	}
	if _, code, err := e.runStatus(ctx, dir, "symbolic-ref", "-q", "HEAD"); err != nil || code != 0 {
		return CombinePreview{}, ErrDetachedHead
	}
	branch, err := e.read(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || strings.TrimSpace(branch) == "" {
		return CombinePreview{}, ErrDetachedHead
	}

	selected, err := cleanCommitHashes(ctx, e, dir, commits)
	if err != nil {
		return CombinePreview{}, err
	}
	if len(selected) < 2 {
		return CombinePreview{}, ErrTooFewCommits
	}
	head, err := e.headCommit(ctx, dir)
	if err != nil {
		return CombinePreview{}, err
	}
	chain, err := e.firstParentChain(ctx, dir, head)
	if err != nil {
		return CombinePreview{}, err
	}

	indices := make([]int, 0, len(selected))
	for hash := range selected {
		index := -1
		for candidate, value := range chain {
			if value == hash {
				index = candidate
				break
			}
		}
		if index < 0 {
			return CombinePreview{}, fmt.Errorf("%w: %s", ErrCombineNotOnBranch, hash)
		}
		indices = append(indices, index)
	}
	sort.Ints(indices)
	if indices[0] != 0 {
		return CombinePreview{}, ErrCombineNotTip
	}
	for position, index := range indices {
		if index != position {
			return CombinePreview{}, ErrCombineNotContiguous
		}
	}
	if len(selected) >= len(chain) {
		return CombinePreview{}, ErrCombineRoot
	}
	parent := chain[len(selected)]
	for hash := range selected {
		parents, err := e.commitParents(ctx, dir, hash)
		if err != nil {
			return CombinePreview{}, err
		}
		if len(parents) > 1 {
			return CombinePreview{}, fmt.Errorf("%w: %s", ErrCombineMerge, hash)
		}
	}

	oldestFirst := make([]string, 0, len(selected))
	for index := len(selected) - 1; index >= 0; index-- {
		oldestFirst = append(oldestFirst, chain[index])
	}
	rows, err := e.commitRows(ctx, dir, oldestFirst)
	if err != nil {
		return CombinePreview{}, err
	}
	messages := make([]string, 0, len(oldestFirst))
	for _, hash := range oldestFirst {
		message, err := e.commitMessage(ctx, dir, hash)
		if err != nil {
			return CombinePreview{}, err
		}
		if message = strings.TrimSpace(message); message != "" {
			messages = append(messages, message)
		}
	}
	clean, err := e.targetClean(ctx, dir)
	if err != nil {
		return CombinePreview{}, err
	}
	published, err := e.publishedSelection(ctx, dir, oldestFirst)
	if err != nil {
		return CombinePreview{}, err
	}

	return CombinePreview{
		Path:             dir,
		Branch:           strings.TrimSpace(branch),
		Head:             head,
		Parent:           parent,
		Commits:          rows,
		SuggestedMessage: strings.Join(messages, "\n\n"),
		Clean:            clean,
		Published:        published,
	}, nil
}

// Combine rewrites the selected tip commits into one commit. It never rebases
// later commits, never resolves conflicts and never force-updates a ref.
func (e *Engine) Combine(ctx context.Context, opts CombineOptions) (Result, error) {
	message := strings.TrimSpace(opts.Message)
	if message == "" {
		return Result{}, ErrEmptyMessage
	}
	preview, err := e.CombinePreview(ctx, opts.Path, opts.Commits)
	if err != nil {
		return Result{}, err
	}
	if !preview.Clean {
		return Result{}, ErrTargetDirty
	}
	if preview.Published && !opts.AllowPublished {
		return Result{}, ErrPublishedHistory
	}
	dir := preview.Path
	author, err := e.commitAuthor(ctx, dir, preview.Commits[0].Hash)
	if err != nil {
		return Result{}, err
	}

	if _, err := e.run(ctx, dir, "reset", "--soft", preview.Parent); err != nil {
		return Result{}, fmt.Errorf("prepare combined commit: %w", err)
	}
	commitArgs := []string{"commit"}
	if author != "" {
		commitArgs = append(commitArgs, "--author="+author)
	}
	commitArgs = append(commitArgs, "-m", message)
	output, err := e.run(ctx, dir, commitArgs...)
	if err != nil {
		// Put HEAD back where it was. The index already holds the old tip tree,
		// so the branch and index are restored without touching the worktree.
		if _, restoreErr := e.run(ctx, dir, "reset", "--soft", preview.Head); restoreErr != nil {
			return Result{}, fmt.Errorf("combine commits: %w (could not restore HEAD: %v)", err, restoreErr)
		}
		return Result{}, fmt.Errorf("combine commits: %w", err)
	}
	head, err := e.headCommit(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	summary := fmt.Sprintf("combined %d commits", len(preview.Commits))
	if strings.TrimSpace(output) != "" {
		summary += "\n" + output
	}
	return Result{State: "succeeded", Output: summary, Commit: head}, nil
}

func (e *Engine) firstParentChain(ctx context.Context, dir, head string) ([]string, error) {
	output, err := e.read(ctx, dir, "rev-list", "--first-parent", head)
	if err != nil {
		return nil, fmt.Errorf("read branch history: %w", err)
	}
	chain := []string{}
	for _, line := range strings.Split(output, "\n") {
		if hash := strings.TrimSpace(line); hash != "" {
			chain = append(chain, hash)
		}
	}
	return chain, nil
}

func (e *Engine) commitParents(ctx context.Context, dir, hash string) ([]string, error) {
	output, err := e.read(ctx, dir, "show", "-s", "--format=%P", hash)
	if err != nil {
		return nil, fmt.Errorf("read commit parents: %w", err)
	}
	return strings.Fields(output), nil
}

func (e *Engine) commitRows(ctx context.Context, dir string, hashes []string) ([]Commit, error) {
	commits := make([]Commit, 0, len(hashes))
	for _, hash := range hashes {
		output, err := e.read(ctx, dir, "show", "-s", "--format=%H%x00%aI%x00%an%x00%D%x00%s%x00%G?%x00%GS", hash)
		if err != nil {
			return nil, fmt.Errorf("read commit: %w", err)
		}
		fields := parseNUL(output, 7)
		if fields == nil {
			return nil, fmt.Errorf("unexpected commit metadata for %s", hash)
		}
		commit := Commit{
			Hash:    fields[0],
			Time:    fields[1],
			Author:  fields[2],
			Refs:    decorationRefs(fields[3]),
			Subject: fields[4],
		}
		commit.Signature, commit.Signer = normalizeSignature(fields[5], fields[6])
		commits = append(commits, commit)
	}
	return commits, nil
}

func (e *Engine) commitAuthor(ctx context.Context, dir, hash string) (string, error) {
	output, err := e.read(ctx, dir, "show", "-s", "--format=%an%x00%ae", hash)
	if err != nil {
		return "", fmt.Errorf("read commit author: %w", err)
	}
	fields := parseNUL(output, 2)
	if fields == nil {
		return "", fmt.Errorf("unexpected commit author for %s", hash)
	}
	name := strings.TrimSpace(fields[0])
	email := strings.TrimSpace(fields[1])
	if name == "" || email == "" {
		return "", nil
	}
	return fmt.Sprintf("%s <%s>", name, email), nil
}

func (e *Engine) publishedSelection(ctx context.Context, dir string, hashes []string) (bool, error) {
	upstream, code, err := e.runStatus(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil || code != 0 {
		return false, nil
	}
	upstream = strings.TrimSpace(upstream)
	if upstream == "" {
		return false, nil
	}
	for _, hash := range hashes {
		if e.isAncestor(ctx, dir, hash, upstream) {
			return true, nil
		}
	}
	return false, nil
}

func cleanCommitHashes(ctx context.Context, e *Engine, dir string, values []string) (map[string]bool, error) {
	selected := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		hash, err := e.resolveRef(ctx, dir, value)
		if err != nil {
			return nil, err
		}
		selected[hash] = true
	}
	return selected, nil
}
