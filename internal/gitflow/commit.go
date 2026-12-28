package gitflow

import (
	"context"
	"fmt"
	"strings"

	"github.com/TheFranconianCoder/tachograph/internal/diffview"
)

// emptyTree is Git's canonical empty tree, the base for a root commit's diff.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// CommitDetail is the metadata, file list and patch of one project commit. It
// matches the snapshot detail shape the timeline already uses.
type CommitDetail struct {
	Hash         string   `json:"hash"`
	Parent       string   `json:"parent,omitempty"`
	Time         string   `json:"time"`
	Kind         string   `json:"kind"`
	Subject      string   `json:"subject"`
	Body         string   `json:"body,omitempty"`
	Author       string   `json:"author,omitempty"`
	Signature    string   `json:"signature,omitempty"`
	Signer       string   `json:"signer,omitempty"`
	SignatureKey string   `json:"signatureKey,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Files        []File   `json:"files"`
	File         string   `json:"file,omitempty"`
	Diff         string   `json:"diff,omitempty"`
	DiffTool     string   `json:"diffTool,omitempty"`
	Truncated    bool     `json:"truncated"`
}

// CommitDetail returns one project commit with its files and a bounded patch.
func (e *Engine) CommitDetail(ctx context.Context, projectPath, hash string, files []string) (CommitDetail, error) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return CommitDetail{}, err
	}
	if project.MainWorktree == "" {
		return CommitDetail{}, fmt.Errorf("%w: project has no checkout", ErrUnknownRepository)
	}
	fullHash, err := e.resolveRef(ctx, project.MainWorktree, hash)
	if err != nil {
		return CommitDetail{}, err
	}
	selected, err := cleanFiles(files)
	if err != nil {
		return CommitDetail{}, err
	}

	detail := CommitDetail{Hash: fullHash, Kind: "commit", Files: []File{}}
	meta, err := e.read(ctx, project.MainWorktree, "show", "-s", "--format=%H%x00%P%x00%aI%x00%an%x00%s%x00%G?%x00%GS%x00%GK%x00%b", fullHash)
	if err != nil {
		return CommitDetail{}, fmt.Errorf("read commit: %w", err)
	}
	fields := parseNUL(meta, 9)
	if fields == nil {
		return CommitDetail{}, fmt.Errorf("unexpected commit metadata")
	}
	detail.Hash = fields[0]
	detail.Time = fields[2]
	detail.Author = fields[3]
	detail.Subject = fields[4]
	detail.Body = strings.TrimSpace(fields[8])
	detail.Signature, detail.Signer = normalizeSignature(fields[5], fields[6])
	detail.SignatureKey = strings.TrimSpace(fields[7])
	if detail.Signature == "" {
		if signed := e.detectSignedCommits(ctx, project.MainWorktree, []string{detail.Hash}); signed[detail.Hash] {
			detail.Signature = "E"
		}
	}
	if parents := strings.Fields(fields[1]); len(parents) > 0 {
		detail.Parent = parents[0]
	}

	tags, err := e.read(ctx, project.MainWorktree, "tag", "--points-at", detail.Hash)
	if err != nil {
		return CommitDetail{}, fmt.Errorf("read commit tags: %w", err)
	}
	detail.Tags = strings.Fields(tags)

	from := emptyTree
	if detail.Parent != "" {
		from = detail.Parent
	}
	changed, filesTruncated, err := e.changedFiles(ctx, project.MainWorktree, from, detail.Hash)
	if err != nil {
		if detail.Parent == "" {
			// `git diff <empty-tree> <root>` is valid, but be explicit when a
			// repository is shallow or the object is missing.
			return CommitDetail{}, err
		}

		return CommitDetail{}, err
	}
	detail.Files = changed
	detail.Truncated = filesTruncated

	if len(selected) > 0 {
		for _, file := range selected {
			if !hasFile(detail.Files, file) {
				return CommitDetail{}, fmt.Errorf("%w: %s", ErrFileNotInCommit, file)
			}
		}
		detail.File = selected[0]
	}

	rendered, err := e.renderer.Render(ctx, diffRequest(project.MainWorktree, from, detail.Hash, selected))
	if err != nil {
		return CommitDetail{}, fmt.Errorf("render commit: %w", err)
	}
	detail.Diff = rendered.Patch
	detail.DiffTool = rendered.Tool
	detail.Truncated = detail.Truncated || rendered.Truncated

	return detail, nil
}

func diffRequest(dir, from, to string, files []string) diffview.Request {
	return diffview.Request{Dir: dir, From: from, To: to, Files: files}
}
