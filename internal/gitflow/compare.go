package gitflow

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/TheFranconianCoder/tachograph/internal/diffview"
)

// ErrFileNotInCompare means the requested path is not part of the comparison.
var ErrFileNotInCompare = errors.New("file not in comparison")

// CompareRef is one side of a comparison.
type CompareRef struct {
	Name string `json:"name"`
	Hash string `json:"hash"`
}

// Commit is one commit row in a comparison.
type Commit struct {
	Hash      string   `json:"hash"`
	Subject   string   `json:"subject"`
	Author    string   `json:"author"`
	Time      string   `json:"time"`
	Signature string   `json:"signature,omitempty"`
	Signer    string   `json:"signer,omitempty"`
	Refs      []string `json:"refs,omitempty"`
}

// File is one changed path. It shares the JSON shape of a snapshot file.
type File struct {
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
	Status  string `json:"status"`
}

// Compare is the result of a branch comparison.
type Compare struct {
	Base      CompareRef `json:"base"`
	Head      CompareRef `json:"head"`
	MergeBase string     `json:"mergeBase,omitempty"`
	Ahead     int        `json:"ahead"`
	Behind    int        `json:"behind"`
	Mode      string     `json:"mode"`
	Worktree  bool       `json:"worktree,omitempty"`
	Unrelated bool       `json:"unrelated,omitempty"`
	Commits   []Commit   `json:"commits"`
	Files     []File     `json:"files"`
	File      string     `json:"file,omitempty"`
	Diff      string     `json:"diff,omitempty"`
	DiffTool  string     `json:"diffTool,omitempty"`
	Truncated bool       `json:"truncated"`
}

// Compare diffs two refs. mode=feature compares merge-base(base, head)..head,
// mode=both compares base..head. The special head "@WORKTREE" uses the current
// working tree as the right side while keeping the committed HEAD for counts
// and the commit list. Commit counts always describe base..HEAD and HEAD..base.
func (e *Engine) Compare(ctx context.Context, projectPath, base, head, mode, file string) (Compare, error) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return Compare{}, err
	}
	if project.MainWorktree == "" {
		return Compare{}, fmt.Errorf("%w: project has no checkout", ErrUnknownRepository)
	}
	if mode == "" {
		mode = "feature"
	}
	if mode != "feature" && mode != "both" {
		return Compare{}, fmt.Errorf("%w: mode must be feature or both", ErrInvalidInput)
	}

	baseHash, err := e.resolveRef(ctx, project.MainWorktree, base)
	if err != nil {
		return Compare{}, err
	}
	worktreeHead := strings.TrimSpace(head) == "@WORKTREE"
	var headHash string
	if worktreeHead {
		headHash, err = e.headCommit(ctx, project.MainWorktree)
	} else {
		headHash, err = e.resolveRef(ctx, project.MainWorktree, head)
	}
	if err != nil {
		return Compare{}, err
	}

	compare := Compare{
		Base:     CompareRef{Name: base, Hash: baseHash},
		Head:     CompareRef{Name: head, Hash: headHash},
		Mode:     mode,
		Worktree: worktreeHead,
		Commits:  []Commit{},
		Files:    []File{},
	}
	compare.Ahead, compare.Behind = e.countRange(ctx, project.MainWorktree, baseHash, headHash)

	diffFrom := baseHash
	if mode == "feature" {
		mergeBase, err := e.mergeBase(ctx, project.MainWorktree, baseHash, headHash)
		if err != nil {
			return Compare{}, err
		}
		if mergeBase == "" {
			compare.Unrelated = true
		} else {
			compare.MergeBase = mergeBase
			diffFrom = mergeBase
		}
	}

	commits, commitsTruncated, err := e.rangeCommits(ctx, project.MainWorktree, baseHash, headHash)
	if err != nil {
		return Compare{}, err
	}
	compare.Commits = commits
	compare.Truncated = commitsTruncated

	var files []File
	var filesTruncated bool
	if worktreeHead {
		files, filesTruncated, err = e.worktreeChangedFiles(ctx, project.MainWorktree, diffFrom)
	} else {
		files, filesTruncated, err = e.changedFiles(ctx, project.MainWorktree, diffFrom, headHash)
	}
	if err != nil {
		return Compare{}, err
	}
	compare.Files = files
	compare.Truncated = filesTruncated

	selected := []string{}
	if strings.TrimSpace(file) != "" {
		cleaned, ok := cleanFilePath(file)
		if !ok {
			return Compare{}, fmt.Errorf("%w: file must be a relative path inside the worktree", ErrInvalidInput)
		}
		if !hasFile(files, cleaned) {
			return Compare{}, fmt.Errorf("%w: %s", ErrFileNotInCompare, cleaned)
		}
		compare.File = cleaned
		selected = append(selected, cleaned)
	}

	request := diffRequest(project.MainWorktree, diffFrom, headHash, selected)
	if worktreeHead {
		request = diffview.Request{Dir: project.MainWorktree, WorktreeFrom: diffFrom, Files: selected}
	}
	rendered, err := e.renderer.Render(ctx, request)
	if err != nil {
		return Compare{}, fmt.Errorf("render comparison: %w", err)
	}
	compare.Diff = rendered.Patch
	compare.DiffTool = rendered.Tool
	compare.Truncated = compare.Truncated || rendered.Truncated

	return compare, nil
}

// countRange reports commits only head has and only base has.
func (e *Engine) countRange(ctx context.Context, dir, base, head string) (ahead, behind int) {
	if output, err := e.read(ctx, dir, "rev-list", "--count", base+".."+head); err == nil {
		ahead = parseInt(output)
	}
	if output, err := e.read(ctx, dir, "rev-list", "--count", head+".."+base); err == nil {
		behind = parseInt(output)
	}

	return ahead, behind
}

// mergeBase returns the best common ancestor or "" for unrelated histories.
func (e *Engine) mergeBase(ctx context.Context, dir, base, head string) (string, error) {
	output, code, err := e.runStatus(ctx, dir, "merge-base", base, head)
	if err != nil {
		return "", fmt.Errorf("find merge base: %w", err)
	}
	if code != 0 {
		return "", nil
	}

	return strings.TrimSpace(output), nil
}

func (e *Engine) rangeCommits(ctx context.Context, dir, base, head string) ([]Commit, bool, error) {
	output, err := e.read(ctx, dir, "log", "--format=%H%x00%aI%x00%an%x00%D%x00%s%x00%G?%x00%GS",
		"--max-count="+strconv.Itoa(maxCompareCommits+1), base+".."+head)
	if err != nil {
		return nil, false, fmt.Errorf("list commits: %w", err)
	}
	commits := make([]Commit, 0, 32)
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := parseNUL(line, 7)
		if fields == nil {
			continue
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
	truncated := len(commits) > maxCompareCommits
	if truncated {
		commits = commits[:maxCompareCommits]
	}
	var unverified []string
	for index := range commits {
		if commits[index].Signature == "" {
			unverified = append(unverified, commits[index].Hash)
		}
	}
	if signed := e.detectSignedCommits(ctx, dir, unverified); signed != nil {
		for index := range commits {
			if commits[index].Signature == "" && signed[commits[index].Hash] {
				commits[index].Signature = "E"
			}
		}
	}

	return commits, truncated, nil
}

// changedFiles lists the changed paths between two commits, capped.
func (e *Engine) changedFiles(ctx context.Context, dir, from, to string) ([]File, bool, error) {
	output, err := e.read(ctx, dir, "diff", "--name-status", "-r", "--find-renames", from, to)
	if err != nil {
		return nil, false, fmt.Errorf("list changed files: %w", err)
	}

	return parseNameStatus(output)
}

func (e *Engine) worktreeChangedFiles(ctx context.Context, dir, from string) ([]File, bool, error) {
	output, err := e.read(ctx, dir, "diff", "--name-status", "-r", "--find-renames", from)
	if err != nil {
		return nil, false, fmt.Errorf("list worktree changes: %w", err)
	}

	return parseNameStatus(output)
}

func parseNameStatus(output string) ([]File, bool, error) {
	files := make([]File, 0, 32)
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		status := fields[0]
		file := File{Path: fields[len(fields)-1]}
		if len(status) > 1 {
			if status[0] == 'R' || status[0] == 'C' {
				if len(fields) >= 3 {
					file.OldPath = fields[1]
				}
			}
			status = status[:1]
		}
		file.Status = status
		files = append(files, file)
		if len(files) >= maxCommitFiles {
			return files, true, nil
		}
	}

	return files, false, nil
}

func hasFile(files []File, path string) bool {
	for _, file := range files {
		if file.Path == path {
			return true
		}
	}

	return false
}
